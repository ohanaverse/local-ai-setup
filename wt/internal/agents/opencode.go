package agents

import (
	"fmt"

	"github.com/ohanaverse/local-ai-setup/wt/internal/agentcaps"
	"github.com/ohanaverse/local-ai-setup/wt/internal/config"
	"github.com/ohanaverse/local-ai-setup/wt/internal/profiles"
)

func init() { register("opencode", func() Driver { return opencodeDriver{} }) }

type opencodeDriver struct{}

// YoloFlag is opencode's "--auto" ("auto-approve permissions that are not
// explicitly denied"), spelled with its value attached. Not an unconditional
// skip — a permission the user's opencode config sets to "deny" stays denied.
// (opencode 1.18 has no "--dangerously-skip-permissions"; passing it is a
// usage error, exit 1.)
//
// Where the flag goes depends on the command. opencode v2.4.6 declares it on
// "run" only: "opencode --auto=true run <prompt>" fails with "Unrecognized
// flag: --auto in command opencode run" (issue #849), while "opencode run
// --auto=true <prompt>" works there and on 1.18, which accepts it in both
// places. So the flag follows "run" whenever "run" is the command: OneShotArgs
// carries it itself (wt smoke does not hand opencode the yolo flag, see
// smoke.runAgent) and ReorderYolo moves it behind a passthrough "run".
//
// The "=true" stays: a bare "--auto" in front of a subcommand takes the
// subcommand as its VALUE on 1.18 ("opencode --auto run <prompt>" lands in the
// default TUI command). An interactive launch still emits it leading.
func (opencodeDriver) YoloFlag() string { return "--auto=true" }

// OpenCode routes through a wt-declared custom provider
// (@ai-sdk/openai-compatible, chat completions wire) in both gateway and
// direct mode. The builtin "openai" provider cannot serve registry ids
// (opencode resolves model ids against its own catalog → "Model not found")
// and its models.dev path speaks the responses API, whose bridged stream
// opencode cannot map.
//
// The model ref is "agent-wt/<provider-side-name>". OpenCode splits model
// refs on the first slash, so "agent-wt/<ModelName>" selects the wt provider
// while the provider-side model name survives verbatim inside it. The
// provider's own models map registers the same name so catalog-unknown IDs
// do not raise ProviderModelNotFoundError. small_model is pinned to the
// same provider so background summarization does not query the endpoint with
// names it does not expose (default gpt-5-nano → 400).
func (opencodeDriver) Build(m config.Model, yolo bool, r Route) LaunchCmd {
	lc := LaunchCmd{Bin: "opencode"}
	if yolo {
		lc.Args = append(lc.Args, opencodeDriver{}.YoloFlag())
	}
	// Native dispatch: opencode has no native provider of its own, so it
	// never received a Native model before the unconfigured-agent passthrough
	// sentinel (issue #147). Without this guard, a native launch would
	// still emit OPENCODE_CONFIG_CONTENT pointing at an empty gateway base
	// URL instead of a bare `opencode` command.
	if m.Native {
		return lc
	}
	baseURL := r.BaseOrigin + "/v1"
	modelRef := opencodeGatewayProviderID + "/" + r.ModelRef
	lc.Env = append(lc.Env, "OPENCODE_CONFIG_CONTENT="+fmt.Sprintf(
		`{"model":%q,"small_model":%q,"provider":{%q:{"npm":"@ai-sdk/openai-compatible","name":"Agent WT Gateway","options":{"baseURL":%q,"apiKey":%q},"models":{%q:{"name":%q}}}}}`,
		modelRef, modelRef, opencodeGatewayProviderID, baseURL, r.APIKey, r.ModelRef, r.Display,
	))
	return lc
}

// ProfileMechanisms declares opencode accepts env and config_file —
// config_file is merged into the OPENCODE_CONFIG_CONTENT env payload
// (internal/profiles' ApplyConfigContent), not written as a separate
// file. The table lives in agentcaps.
func (opencodeDriver) ProfileMechanisms() []profiles.Mechanism {
	return agentcaps.ProfileMechanisms("opencode")
}

// opencodeGatewayProviderID names the custom provider wt declares in
// OPENCODE_CONFIG_CONTENT for both LiteLLM-routed and direct launches. It
// must not collide with a models.dev-known provider id (those get catalog-
// validated); a unique id + npm @ai-sdk/openai-compatible makes opencode treat
// it as fully custom.
const opencodeGatewayProviderID = "agent-wt"

// OneShotArgs runs a single prompt non-interactively and exits — used by
// wt smoke to verify a model works through this agent.
// The skip-permissions flag follows "run" (see YoloFlag): a one-shot prompt has
// no TTY to answer a permission prompt, so it is always on.
func (d opencodeDriver) OneShotArgs(prompt string) []string {
	return []string{"run", d.YoloFlag(), prompt}
}

// ReorderYolo moves the leading yolo flag behind a passthrough "run"
// ("--auto=true run X" becomes "run --auto=true X"), the only place opencode
// v2.4.6 accepts it for that command. args is the argv after the binary.
func (d opencodeDriver) ReorderYolo(args []string) []string {
	if len(args) >= 2 && args[0] == d.YoloFlag() && args[1] == "run" {
		return append([]string{"run", args[0]}, args[2:]...)
	}
	return args
}
