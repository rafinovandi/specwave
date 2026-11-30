// Package stage detects the OpenSpec stage of a change from the skills agents
// invoke and the `openspec` commands they run (ARCHITECTURE §7.1, priorities 2
// and 3), ahead of the CLI reconciliation of add-openspec-reconciler.
//
// A Detector reads neutral CrewEvents only (internal/event is its one
// import from this module): `note` events of type `skill`, and `tool.*`
// events for the Bash and Skill tools. For each signal it returns
// `stage.enter` / `stage.exit` events marked with payload `source`
// ("skill" or "bash") and adds a coalesced reconcile request, available
// through Detector.Requests.
//
// Skill names are discovered from directory names at `session.start`, never
// by opening a file, with a built-in table recorded from OpenSpec 1.17.0 and
// 2.2.0 as the fallback. With capture off the adapter keeps no Bash command,
// so only skill signals are produced.
package stage
