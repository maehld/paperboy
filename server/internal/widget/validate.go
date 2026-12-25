package widget

import (
	"context"

	"github.com/maehld/paperboy/sdk/plugin"
)

// validateConfigVersion is the protocol version that adds validate_config
// (ADR 0267).
const validateConfigVersion = 17

// ValidateConfig asks a fresh process of spec whether the candidate config is
// valid (ADR 0267). The process receives only validate_config: no configure,
// no state request, no state directory and no background work. It stops after
// the answer. supported is false when the plugin speaks protocol 16 or older
// and cannot answer the request.
func (h *Host) ValidateConfig(ctx context.Context, spec Spec, cfg map[string]any) (errs []plugin.ConfigError, supported bool, err error) {
	h.mu.Lock()
	env := h.env
	base := h.ctx
	h.mu.Unlock()
	if base == nil {
		base = context.Background()
	}
	if err := base.Err(); err != nil {
		return nil, false, err
	}
	// Validation is read-only: no state directory is created or read.
	spec.StateDir = ""
	spec.Config = cfg
	p, err := startProcess(base, spec, func(string, []string) {}, nil, h.wireNamed(spec.Name))
	if err != nil {
		return nil, false, classify(err, errProcess)
	}
	defer p.stop()
	msg, err := p.request(ctx, plugin.Request{
		Version: plugin.Version, Action: plugin.ActionValidateConfig,
		Language: env.Language, Timezone: env.Timezone, Now: h.now(), Config: cfg,
	})
	// An older plugin answers "unknown action" with its own protocol version.
	// It has no validation request, so the editor keeps its static checks.
	if msg.Version > 0 && msg.Version < validateConfigVersion {
		return nil, false, nil
	}
	if err != nil {
		return nil, true, err
	}
	return msg.ConfigErrors, true, nil
}
