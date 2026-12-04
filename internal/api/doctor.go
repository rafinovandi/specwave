package api

import (
	"github.com/santekno/specwave/internal/adapter/claudecode"
	"github.com/santekno/specwave/internal/doctor"
)

// DoctorHarness returns the harness-specific parts of `specwave doctor`
// (change add-cli-diagnostics, FR-05, FR-14), or false for a harness
// Specwave has no adapter for. internal/doctor stays harness-neutral.
func DoctorHarness(harness string) (doctor.Harness, bool) {
	switch harness {
	case claudecode.Harness:
		return doctor.Harness{
			Name:      claudecode.DisplayName,
			CLI:       claudecode.CLI,
			Min:       claudecode.MinVersion,
			UpdateFix: claudecode.UpdateCommand,
			Version:   claudecode.HarnessVersion,
			Supported: claudecode.VersionSupported,
			ConfigDir: claudecode.ConfigDir,
			Wiring: func(configDir, projectDir string) doctor.Wiring {
				w := claudecode.WiringOf(configDir, projectDir)
				return doctor.Wiring{
					Required: claudecode.HookEvents(),
					Missing:  w.Missing,
					Sources:  w.Sources,
					Warnings: w.Warnings,
					Fix:      w.Fix,
					HTTPOnly: w.HTTPOnly,
					Project:  projectDir,
				}
			},
		}, true
	}
	return doctor.Harness{}, false
}
