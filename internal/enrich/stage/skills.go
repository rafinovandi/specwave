package stage

import (
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/santekno/specwave/internal/event"
)

// entry is what an OpenSpec skill means for stage detection.
type entry struct {
	// stage is the stage the skill starts, "" for an OpenSpec skill that
	// starts none (sync, update, continue, onboard, the router): it still
	// requests a reconciliation.
	stage string
	// mapped is false for an `openspec-*` skill whose name matches no rule:
	// invoking it records a note instead of guessing a stage.
	mapped bool
}

// table maps a normalised skill name to its meaning. A table is immutable
// after it is built; the detector swaps whole tables.
type table map[string]entry

// suffixRules map the end of an OpenSpec skill name to a stage. Longer
// suffixes come first so `-bulk-archive-change` is not read as
// `-archive-change` (both archive, but the order keeps the intent clear).
var suffixRules = []struct{ suffix, stage string }{
	{"-bulk-archive-change", event.StageArchive},
	{"-archive-change", event.StageArchive},
	{"-apply-change", event.StageApply},
	{"-verify-change", event.StageVerify},
	{"-new-change", event.StagePropose},
	{"-ff-change", event.StagePropose},
	{"-propose", event.StagePropose},
	{"-explore", event.StageExplore},
	// OpenSpec skills that start no stage but still change OpenSpec state.
	{"-continue-change", ""},
	{"-sync-specs", ""},
	{"-update-change", ""},
	{"-onboard", ""},
}

// mapName applies the suffix rules to an `openspec` or `openspec-*` name.
func mapName(name string) entry {
	if name == "openspec" {
		return entry{mapped: true} // the OpenSpec 2.2 router skill
	}
	for _, r := range suffixRules {
		if strings.HasSuffix(name, r.suffix) {
			return entry{stage: r.stage, mapped: true}
		}
	}
	return entry{}
}

// opsxStage maps the verbs of the OpenSpec 1.x `/opsx:<verb>` commands,
// removed in 2.0 (RESEARCH §2) but still used by projects on 1.x.
var opsxStage = map[string]string{
	"explore": event.StageExplore, "propose": event.StagePropose,
	"new": event.StagePropose, "ff": event.StagePropose,
	"apply": event.StageApply, "verify": event.StageVerify,
	"archive": event.StageArchive, "bulk-archive": event.StageArchive,
	"continue": "", "sync": "", "update": "", "onboard": "",
}

// fallbackNames are the OpenSpec skill names recorded in
// testdata/openspec/1.17.0/skills and testdata/openspec/2.2.0/skills
// (2026-11-30). They keep detection working when discovery finds nothing.
var fallbackNames = []string{
	"openspec",
	"openspec-apply-change", "openspec-archive-change",
	"openspec-bulk-archive-change", "openspec-continue-change",
	"openspec-explore", "openspec-ff-change", "openspec-new-change",
	"openspec-onboard", "openspec-propose", "openspec-sync-specs",
	"openspec-update-change", "openspec-verify-change",
}

// fallbackTable is the built-in table. It is never mutated.
var fallbackTable = func() table {
	t := make(table, len(fallbackNames)+len(opsxStage))
	for _, n := range fallbackNames {
		t[n] = mapName(n)
	}
	for verb, st := range opsxStage {
		t["opsx:"+verb] = entry{stage: st, mapped: true}
	}
	return t
}()

// buildTable overlays discovered skill names on the fallback table: a
// discovered name is mapped by suffix, and wins over the fallback entry.
func buildTable(names []string) table {
	t := make(table, len(fallbackTable)+len(names))
	for k, v := range fallbackTable {
		t[k] = v
	}
	for _, n := range names {
		t[n] = mapName(n)
	}
	return t
}

// normalizeSkill returns the lookup key for an invoked skill name: lower
// case, with a plugin or namespace prefix removed (`plugin:openspec-explore`
// becomes `openspec-explore`) except for the 1.x `opsx:` commands.
func normalizeSkill(name string) string { return strings.ToLower(trimSkill(name)) }

// trimSkill is normalizeSkill without the case folding: the name as the
// model wrote it, minus the space, slash and plugin prefix. A note stores
// this form, because lower-casing a name changes what the redactor can match
// (an AWS access key id is upper case only, SEC-06).
func trimSkill(name string) string {
	name = strings.TrimPrefix(strings.TrimSpace(name), "/")
	if i := strings.LastIndexByte(name, ':'); i >= 0 {
		if strings.HasSuffix(strings.ToLower(name[:i]), "opsx") {
			return "opsx" + name[i:]
		}
		name = name[i+1:]
	}
	return name
}

// isOpenspecName reports whether a normalised name belongs to OpenSpec.
func isOpenspecName(name string) bool {
	return name == "openspec" || strings.HasPrefix(name, "openspec-") || strings.HasPrefix(name, "opsx:")
}

// lookup returns the meaning of an invoked skill and whether it is an
// OpenSpec skill at all.
func (t table) lookup(name string) (entry, bool) {
	key := normalizeSkill(name)
	if e, ok := t[key]; ok {
		return e, true
	}
	if isOpenspecName(key) {
		return entry{}, true
	}
	return entry{}, false
}

// ReadDirFunc lists a directory. Discovery uses it and nothing else, so
// skill files can never be opened (ADR-009: no markdown is read).
type ReadDirFunc func(dir string) ([]fs.DirEntry, error)

// skillRoots are the directories searched for installed skills, project
// roots first (ARCHITECTURE §7.1). The cwd comes from a hook payload, which
// needs no token, so it picks a project root only when it is absolute, clean,
// not a UNC or other network path, and equal to or inside the server's
// project directory (as given and with symlinks resolved) or the home
// directory; any other cwd is ignored and only
// the home roots are searched. Otherwise a local process could make the
// server open any directory, or on Windows start an SMB connection (SEC-04).
func skillRoots(cwd, home string, projectDirs ...string) []string {
	var roots []string
	if trustedCwd(cwd, home, projectDirs) {
		roots = append(roots, filepath.Join(cwd, ".agents", "skills"), filepath.Join(cwd, ".claude", "skills"))
	}
	if home != "" && filepath.IsAbs(home) {
		roots = append(roots, filepath.Join(home, ".agents", "skills"), filepath.Join(home, ".claude", "skills"))
	}
	return roots
}

// trustedCwd reports whether a payload cwd may be searched for skills.
func trustedCwd(cwd, home string, projectDirs []string) bool {
	if cwd == "" || !filepath.IsAbs(cwd) || filepath.Clean(cwd) != cwd {
		return false
	}
	if strings.HasPrefix(filepath.VolumeName(cwd), `\\`) || strings.HasPrefix(cwd, `\\`) || strings.HasPrefix(cwd, "//") {
		return false
	}
	for _, base := range append([]string{home}, projectDirs...) {
		// A file system root as a base would trust every absolute cwd.
		if base != "" && filepath.IsAbs(base) && filepath.Dir(filepath.Clean(base)) != filepath.Clean(base) && within(filepath.Clean(base), cwd) {
			return true
		}
	}
	return false
}

// within reports whether p equals base or lies under it. Both are clean
// absolute paths.
func within(base, p string) bool {
	rel, err := filepath.Rel(base, p)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// discoverNames lists the OpenSpec skill directory names under roots,
// deduplicated and sorted. Only directory entries (or symlinks to them,
// which is how ~/.claude/skills links to ~/.agents/skills) are considered;
// a missing or unreadable root is skipped.
func discoverNames(readDir ReadDirFunc, roots []string) []string {
	seen := map[string]struct{}{}
	for _, root := range roots {
		entries, err := readDir(root)
		if err != nil {
			continue
		}
		for _, e := range entries {
			n := e.Name()
			if !(e.IsDir() || e.Type()&fs.ModeSymlink != 0) {
				continue
			}
			if (n == "openspec" || strings.HasPrefix(n, "openspec-")) && event.ValidIdent(n) {
				seen[n] = struct{}{}
			}
		}
	}
	names := make([]string, 0, len(seen))
	for n := range seen {
		names = append(names, n)
	}
	sort.Strings(names)
	return names
}

// osReadDir is the production ReadDirFunc.
func osReadDir(dir string) ([]fs.DirEntry, error) { return os.ReadDir(dir) }
