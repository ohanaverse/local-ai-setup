package modelsetup

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/ohanaverse/local-ai-setup/wt/internal/modelping"
	"github.com/ohanaverse/local-ai-setup/wt/internal/servestate"
)

// The restart's tunables are variables so a test shrinks them on the fake
// clock; nothing else changes them.
var (
	// RestartTimeout is how long the wait for the new server polls.
	RestartTimeout = 120 * time.Second
	// RestartPoll is the pause between two looks at the runtime record.
	RestartPoll = 500 * time.Millisecond
	// BootstrapRetryWindow is how long a reload retries a bootstrap launchd
	// refuses while it still lists the label.
	BootstrapRetryWindow = 45 * time.Second
	// BootstrapRetryEvery is the pause between two of those retries.
	BootstrapRetryEvery = time.Second
)

// maxLogLine caps the err.log line a failure quotes, in runes.
const maxLogLine = 200

// ServiceResult is what ApplyService did: the steps that ran, the one that
// failed and why, whether anything was changed, and what the new server
// reported. It never holds a token.
type ServiceResult struct {
	Done     []Step
	Failed   *Step
	Err      error
	Warnings []string
	Notes    []string
	// Recovery is one line to run by hand after a failure ("" when nothing
	// was changed and nothing need be done).
	Recovery string
	// Changed is true from the moment a launchd change was issued, whether or
	// not the call returned an error.
	Changed bool
	// PID, Listen and Started are the new server's, set when it answered.
	PID     int
	Listen  string
	Started time.Time
}

// serviceEndpoint is the plain-http endpoint of listen, used when the runtime
// record cannot give one.
func serviceEndpoint(listen string, token string) modelping.Endpoint {
	return modelping.Endpoint{URL: servestate.DialURL(listen), Token: token}
}

// ApplyService executes p's steps in order under the plan's lock and stops at
// the first failure. It calls progress with one short line before each step.
// It reads no client sessions (ObserveService did, once) and never holds the
// token: the wait reads the file's current content into a local, hands it to
// the ping seam and drops it.
func ApplyService(ctx context.Context, env Env, p ServicePlan, progress func(string)) ServiceResult {
	if progress == nil {
		progress = func(string) {}
	}
	if p.LockPath == "" {
		return applyServiceSteps(ctx, env, p, progress)
	}
	var r ServiceResult
	if err := env.FS.WithLock(p.LockPath, func() error {
		r = applyServiceSteps(ctx, env, p, progress)
		return nil
	}); err != nil {
		return ServiceResult{Err: fmt.Errorf("take the setup lock %s: %w", p.LockPath, err), Recovery: "nothing was changed: no step ran"}
	}
	return r
}

func applyServiceSteps(ctx context.Context, env Env, p ServicePlan, progress func(string)) ServiceResult {
	if p.Restart == RestartReload {
		return applyReload(ctx, env, p, progress)
	}
	var r ServiceResult
	// loaded says whether launchd lists the job as far as this apply knows:
	// it picks the by-hand recovery.
	loaded := p.Restart != RestartBootstrap
	fail := func(s Step, err error) ServiceResult {
		r.Failed = &s
		r.Err = fmt.Errorf("%s: %w", stepLabel(s), err)
		r.Recovery = serviceRecovery(env, p, loaded)
		return r
	}
	for _, s := range p.Steps {
		if err := ctx.Err(); err != nil {
			return fail(s, err)
		}
		progress(stepLabel(s))
		switch {
		case s.Kind == StepKickstart:
			r.Changed = true
			if err := env.Launchd.Kickstart(ctx, AgentLabel, true); err != nil {
				return fail(s, err)
			}
		case s.Kind == StepBootstrap && p.Restart == RestartBootstrap:
			r.Changed = true
			if err := env.Launchd.Bootstrap(ctx, s.Path); err != nil {
				return fail(s, err)
			}
			loaded = true
		case s.Kind == StepWait && s.Action == ActionWaitNewServer:
			if err := waitNewServer(ctx, env, p, &r); err != nil {
				return fail(s, err)
			}
		default:
			// A step this engine does not run for the plan's restart kind
			// stops the apply here.
			return fail(s, fmt.Errorf("the %s restart has no %s step this engine runs", p.Restart, s.Kind))
		}
		r.Done = append(r.Done, s)
	}
	return r
}

// reloadSteps picks the three steps of a reload plan: the bootout, the
// bootstrap and the wait. ok is false for a plan that does not hold all three
// (nothing is then changed).
func reloadSteps(p ServicePlan) (out, in, wait Step, ok bool) {
	var haveOut, haveIn, haveWait bool
	for _, s := range p.Steps {
		switch {
		case s.Kind == StepBootout && !haveOut:
			out, haveOut = s, true
		case s.Kind == StepBootstrap && !haveIn:
			in, haveIn = s, true
		case s.Kind == StepWait && s.Action == ActionWaitNewServer && !haveWait:
			wait, haveWait = s, true
		}
	}
	return out, in, wait, haveOut && haveIn && haveWait
}

// applyReload is the reload restart: bootout, then bootstrap, then the wait.
// Between the bootout and the accepted bootstrap the server is unloaded, so
// the whole window runs on a context the caller cannot cancel and under the
// signal shield: a Ctrl-C there would strand the server unloaded. The shield
// is lifted exactly once, after the bootstrap was accepted (the wait is
// interruptible again) or, when it never was, after the by-hand recovery has
// been handed to progress. A write of the restart-last file is best effort
// and holds no token.
func applyReload(ctx context.Context, env Env, p ServicePlan, progress func(string)) ServiceResult {
	var r ServiceResult
	release := env.shield()
	lifted := false
	lift := func() {
		if !lifted {
			lifted = true
			release()
		}
	}
	outStep, inStep, waitStep, ok := reloadSteps(p)
	if !ok {
		lift()
		r.Err = errors.New("the reload plan lacks its bootout, bootstrap or wait step; nothing was changed")
		return r
	}
	if err := ctx.Err(); err != nil {
		lift()
		r.Failed = &outStep
		r.Err = fmt.Errorf("%s: %w", stepLabel(outStep), err)
		return r
	}
	// From here until the bootstrap is accepted or the window ends nothing the
	// caller does can cancel a call.
	ctx2 := context.WithoutCancel(ctx)
	uid := strconv.Itoa(env.Host.UID())
	byHandStart := "launchctl bootstrap gui/" + uid + " " + p.PlistPath
	last := func(state, recovery string) {
		if p.LastPath == "" {
			return
		}
		body := "state: " + state + "\nplist: " + p.PlistPath + "\nlisten: " + p.Listen + "\n"
		if recovery != "" {
			body += "recovery: " + recovery + "\n"
		}
		if err := env.FS.WriteAtomic(p.LastPath, []byte(body), 0o600); err != nil {
			r.Warnings = append(r.Warnings, "could not write "+p.LastPath+": "+modelping.Clean(fsReason(err)))
		}
	}

	progress(stepLabel(outStep))
	last("bootout starting", "if the server is gone: "+byHandStart)
	warning, err := bootout(ctx2, env, AgentLabel)
	if err != nil {
		// Launchd still lists the job (or the bootout was never accepted):
		// nothing was unloaded as far as is known.
		r.Failed = &outStep
		r.Err = fmt.Errorf("%s: %w", stepLabel(outStep), err)
		r.Recovery = "check with: launchctl print gui/" + uid + "/" + AgentLabel + "; if it is gone, start it by hand: " + byHandStart
		last("bootout failed, the server was not stopped", r.Recovery)
		lift()
		return r
	}
	r.Changed = true
	if warning != "" {
		r.Warnings = append(r.Warnings, warning)
	}
	r.Done = append(r.Done, outStep)

	progress(stepLabel(inStep))
	deadline := env.Host.Now().Add(BootstrapRetryWindow)
	var berr error
	for {
		if berr = env.Launchd.Bootstrap(ctx2, p.PlistPath); berr == nil {
			break
		}
		if !env.Host.Now().Before(deadline) {
			break
		}
		if serr := env.Host.Sleep(ctx2, BootstrapRetryEvery); serr != nil {
			berr = fmt.Errorf("%w (retry interrupted: %v)", berr, serr)
			break
		}
	}
	if berr != nil {
		r.Failed = &inStep
		r.Err = fmt.Errorf("%s: %w", stepLabel(inStep), berr)
		r.Recovery = "to start it by hand: " + byHandStart
		last("bootstrap failed, the server is unloaded", r.Recovery)
		// The recovery is out before the shield drops: a second Ctrl-C may
		// escape only once the user has been told what to run.
		progress(r.Recovery)
		lift()
		return r
	}
	r.Done = append(r.Done, inStep)
	last("bootstrapped, waiting for the new server", "")
	lift()

	progress(stepLabel(waitStep))
	if werr := waitNewServer(ctx, env, p, &r); werr != nil {
		r.Failed = &waitStep
		r.Err = fmt.Errorf("%s: %w", stepLabel(waitStep), werr)
		r.Recovery = serviceRecovery(env, p, true)
		last("the new server did not answer: "+modelping.Clean(werr.Error()), r.Recovery)
		return r
	}
	r.Done = append(r.Done, waitStep)
	last("done, the new server answers", "")
	return r
}

// serviceRecovery is the one by-hand line for a restart that did not finish;
// it holds no token.
func serviceRecovery(env Env, p ServicePlan, loaded bool) string {
	uid := strconv.Itoa(env.Host.UID())
	if !loaded {
		return "to start it by hand: launchctl bootstrap gui/" + uid + " " + p.PlistPath
	}
	return "to restart it by hand: launchctl kickstart -k gui/" + uid + "/" + AgentLabel
}

// waitNewServer polls the runtime record until a new server (another pid, or
// a later start) is alive and answers the token file's current content, or
// RestartTimeout has passed on the Host clock. On success it fills r's PID,
// Listen and Started.
func waitNewServer(ctx context.Context, env Env, p ServicePlan, r *ServiceResult) error {
	deadline := env.Host.Now().Add(RestartTimeout)
	for {
		var (
			rec      servestate.Record
			haveRec  bool
			pingFail string
			newDead  bool
		)
		if cur, ok, err := env.Record.Read(); err == nil && ok {
			rec, haveRec = cur, true
		}
		if haveRec && (rec.PID != p.Before.PID || rec.Started.After(p.Before.Started)) {
			if !env.pidAlive(rec.PID) {
				newDead = true
			} else if fail := pingNewServer(ctx, env, p, rec); fail == "" {
				r.PID, r.Listen, r.Started = rec.PID, rec.Listen, rec.Started
				return nil
			} else {
				pingFail = fail
			}
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if !env.Host.Now().Before(deadline) {
			return errors.New(timeoutText(env, p, rec, haveRec, pingFail, newDead))
		}
		if err := env.Host.Sleep(ctx, RestartPoll); err != nil {
			return err
		}
	}
}

// pingNewServer asks the new server whether it answers the token file's
// current content; "" is an answer, anything else is why it did not. The token
// lives in a local for the call and is never formatted.
func pingNewServer(ctx context.Context, env Env, p ServicePlan, rec servestate.Record) string {
	raw, err := env.FS.ReadFile(p.TokenFile)
	if err != nil {
		return "cannot read the token file " + p.TokenFile + ": " + modelping.Clean(fsReason(err))
	}
	tok := strings.TrimSpace(string(raw))
	ep, eerr := rec.Endpoint(tok)
	if eerr != nil {
		ep = serviceEndpoint(p.Listen, tok)
	}
	_, _, _, perr := env.Net.Ping(ctx, ep)
	if perr == nil {
		return ""
	}
	var unauth *modelping.UnauthorizedError
	var trust *modelping.TLSTrustError
	var head string
	switch {
	case errors.As(perr, &unauth):
		head = "the new wt-model answers but refuses the token in " + p.TokenFile
	case errors.As(perr, &trust):
		head = "the new wt-model answers over TLS but its certificate is not trusted"
	default:
		addr := rec.Listen
		if addr == "" {
			addr = p.Listen
		}
		head = "the new wt-model has not answered at " + servestate.DialAddr(addr)
	}
	cause := modelping.Clean(perr.Error())
	if tok != "" {
		// An error from a seam may quote what it was given; the token never
		// reaches a message, whatever the cause says.
		cause = strings.ReplaceAll(cause, tok, "[token]")
	}
	if cause != "" {
		head += ": " + cause
	}
	return head
}

// timeoutText says why the wait ran out, from what its last look saw.
func timeoutText(env Env, p ServicePlan, rec servestate.Record, haveRec bool, pingFail string, newDead bool) string {
	switch {
	case pingFail != "":
		return pingFail
	case newDead:
		msg := fmt.Sprintf("the new wt-model (pid %d) exited at once", rec.PID)
		if line := lastErrLogLine(env); line != "" {
			msg += ": " + line
		}
		return msg
	case haveRec && rec.PID == p.Before.PID && env.pidAlive(p.Before.PID):
		return fmt.Sprintf("the old wt-model (pid %d) is still shutting down and no new server has started; nothing was lost: wait, then run wt-model token status", p.Before.PID)
	}
	return fmt.Sprintf("no new wt-model started within %s; run wt-model token status", RestartTimeout)
}

// lastErrLogLine is the last non-empty line of the agent's stderr log, cleaned
// and capped; a missing or unreadable log gives "".
func lastErrLogLine(env Env) string {
	raw, err := env.FS.ReadFile(errLogPath(env, Plan{}))
	if err != nil {
		return ""
	}
	lines := strings.Split(string(raw), "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		line := modelping.Clean(lines[i])
		if line == "" {
			continue
		}
		if r := []rune(line); len(r) > maxLogLine {
			line = string(r[:maxLogLine])
		}
		return line
	}
	return ""
}
