package openspec

import "github.com/santekno/specwave/internal/event"

// artifactStage maps an artifact id of the default `spec-driven` schema to
// its stage (ARCHITECTURE §7.1). Artifacts of other schemas are carried in
// the event but produce no stage (custom schemas are v0.3).
var artifactStage = map[string]string{
	"proposal": event.StagePropose,
	"specs":    event.StageSpecs,
	"design":   event.StageDesign,
	"tasks":    event.StageTasks,
}

// Artifact status words of the CLI.
const (
	artDone    = "done"
	artReady   = "ready"
	artBlocked = "blocked"
)

// Stages computes the per-stage status a reconciliation reports for one
// change (FR-23):
//
//   - a planning stage is done when its artifact is done, blocked when the
//     artifact is blocked or lists missing dependencies, and queued when it
//     is ready. queued means "the CLI knows nothing more": it never says the
//     stage is running, which only agent activity shows, so the projector
//     does not let it lower a running stage.
//   - apply is done when every task is complete, running while
//     0 < completed < total, and queued otherwise. It is never blocked: its
//     dependency shows on the tasks stage.
//   - archive is done once archived, and absent otherwise.
//
// explore and verify have no artifact and are never reported. A status word
// the CLI adds later is not mapped, so that stage is left out.
//
// With haveCounts false (the change is not in `openspec list`) the task
// counts are unknown and apply is left out too.
func Stages(c ChangeStatus, completed, total int, haveCounts, archived bool) map[string]string {
	out := map[string]string{}
	for _, a := range c.Artifacts {
		stage, ok := artifactStage[a.ID]
		if !ok {
			continue
		}
		switch {
		case a.Status == artDone:
			out[stage] = event.StatusDone
		case a.Status == artBlocked || len(a.MissingDeps) > 0:
			out[stage] = event.StatusBlocked
		case a.Status == artReady:
			out[stage] = event.StatusQueued
		}
	}
	if haveCounts {
		switch {
		case total > 0 && completed >= total:
			out[event.StageApply] = event.StatusDone
		case completed > 0:
			out[event.StageApply] = event.StatusRunning
		default:
			out[event.StageApply] = event.StatusQueued
		}
	}
	if archived {
		out[event.StageArchive] = event.StatusDone
	}
	return out
}
