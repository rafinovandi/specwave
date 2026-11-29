package config

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/santekno/specwave/internal/brand"
)

// fileName is the name of both config files.
const fileName = "config.yaml"

// maxFileSize bounds a config file; anything larger is a mistake.
const maxFileSize = 1 << 20

// Options are the inputs of Load. The zero value loads defaults only.
type Options struct {
	// Dir is the project directory. The project file is
	// Dir/.specwave/config.yaml.
	Dir string
	// Environ is the process environment as "NAME=value" pairs, normally
	// os.Environ(). It supplies the SPECWAVE_* overrides and HOME /
	// XDG_CONFIG_HOME for locating the user file. Nil means an empty
	// environment: no overrides and no user file.
	Environ []string
	// Flags are the command-line values the user set explicitly. Flags left
	// at their default must not be listed, or they would win over files.
	Flags []Flag
}

// Flag is one explicitly set command-line value.
type Flag struct {
	Key   string // configuration key, e.g. KeyPort
	Name  string // flag as the user knows it, e.g. "--port"
	Value string // raw text, parsed like an environment value
}

// Warning is a problem that does not stop start-up: an unknown key.
type Warning struct {
	Key     string
	Origin  Origin
	Suggest string // closest known key, or empty
}

func (w Warning) String() string {
	s := fmt.Sprintf("unknown key %q in %s is ignored", w.Key, w.Origin)
	if w.Suggest != "" {
		s += fmt.Sprintf("; did you mean %q?", w.Suggest)
	}
	return s
}

// ProjectFile returns the project config file path for project directory dir.
func ProjectFile(dir string) string {
	return filepath.Join(dir, brand.DirName, fileName)
}

// UserFile returns the user config file path for the given environment:
// $XDG_CONFIG_HOME/specwave/config.yaml when XDG_CONFIG_HOME is an absolute
// path, otherwise $HOME/.config/specwave/config.yaml (USERPROFILE stands in
// for HOME on Windows). It returns "" when neither is set.
func UserFile(environ []string) string {
	if x := lookupEnv(environ, "XDG_CONFIG_HOME"); x != "" && filepath.IsAbs(x) {
		return filepath.Join(x, brand.Name, fileName)
	}
	home := lookupEnv(environ, "HOME")
	if home == "" && runtime.GOOS == "windows" {
		home = lookupEnv(environ, "USERPROFILE")
	}
	if home == "" {
		return ""
	}
	return filepath.Join(home, ".config", brand.Name, fileName)
}

// lookupEnv returns the last value of name in environ, like os.Getenv on a
// process whose environment is environ.
func lookupEnv(environ []string, name string) string {
	v := ""
	for _, kv := range environ {
		if k, val, ok := strings.Cut(kv, "="); ok && k == name {
			v = val
		}
	}
	return v
}

// rawValue is one value before decoding: a YAML node from a file, or text
// from the environment or a flag.
type rawValue struct {
	node   *yaml.Node
	text   string
	origin Origin
}

type layer map[string]rawValue

// Load resolves the configuration. Warnings list unknown keys; they never
// stop start-up. A non-nil error lists every problem found, one per line,
// and the returned Config is then the zero value. Load reads files but
// writes nothing.
func Load(opts Options) (Config, []Warning, error) {
	var (
		layers []layer // lowest priority first
		warns  []Warning
		errs   []error
	)
	addFile := func(path string, src Source) {
		l, w, err := readFile(path, src)
		warns = append(warns, w...)
		if err != nil {
			errs = append(errs, err)
			return
		}
		layers = append(layers, l)
	}
	if path := UserFile(opts.Environ); path != "" {
		addFile(path, SourceUser)
	}
	addFile(ProjectFile(opts.Dir), SourceProject)

	envLayer, w := fromEnv(opts.Environ)
	warns = append(warns, w...)
	layers = append(layers, envLayer)

	flagLayer, err := fromFlags(opts.Flags)
	if err != nil {
		errs = append(errs, err)
	}
	layers = append(layers, flagLayer)
	if len(errs) > 0 {
		return Config{}, warns, errors.Join(errs...)
	}

	merged := layer{}
	for _, l := range layers {
		for k, v := range l {
			merged[k] = v
		}
	}
	// Decode and validate each winning value; collect every problem, in
	// key order, so one run shows them all.
	cfg := Default()
	for i := range defs {
		d := &defs[i]
		r, ok := merged[d.key]
		if !ok {
			continue
		}
		if fe := decode(d, r, &cfg); fe != nil {
			errs = append(errs, fe)
			continue
		}
		if cfg.origins == nil {
			cfg.origins = map[string]Origin{}
		}
		cfg.origins[d.key] = r.origin
		if fe := cfg.check(d); fe != nil {
			errs = append(errs, fe)
		}
	}
	if len(errs) > 0 {
		return Config{}, warns, errors.Join(errs...)
	}
	return cfg, warns, nil
}

// Validate checks every value against its allowed range or set and returns
// one FieldError per invalid key, joined, or nil. Load has already applied
// it to its result.
func (c Config) Validate() error {
	var errs []error
	for i := range defs {
		if fe := c.check(&defs[i]); fe != nil {
			errs = append(errs, fe)
		}
	}
	return errors.Join(errs...)
}

// check validates the value of one key.
func (c Config) check(d *keyDef) *FieldError {
	origin, _ := c.Origin(d.key)
	switch p := d.ptr(&c).(type) {
	case *int:
		v := *p
		if v >= d.min && v <= d.max {
			return nil
		}
		reason := "is out of range"
		if v > d.max && d.tooLarge != "" {
			reason = d.tooLarge
		}
		return &FieldError{Key: d.key, Value: strconv.Itoa(v), Origin: origin, Reason: reason, Allow: d.allowed()}
	case *string:
		v := *p
		switch {
		case len(d.oneOf) > 0 && !contains(d.oneOf, v):
			return &FieldError{Key: d.key, Value: strconv.Quote(v), Origin: origin, Reason: "is not allowed", Allow: d.allowed()}
		case len(d.oneOf) == 0 && (strings.TrimSpace(v) == "" || strings.ContainsRune(v, 0)):
			return &FieldError{Key: d.key, Value: strconv.Quote(v), Origin: origin, Reason: "is not a usable path", Allow: d.allowed()}
		}
	}
	return nil
}

func contains(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}

// decode stores r into the field of cfg that d describes, or reports a type
// error.
func decode(d *keyDef, r rawValue, cfg *Config) *FieldError {
	bad := func() *FieldError {
		return &FieldError{Key: d.key, Value: r.describe(), Origin: r.origin, Reason: "must be " + d.kind.String(), Allow: d.allowed()}
	}
	switch p := d.ptr(cfg).(type) {
	case *int:
		if r.node != nil {
			if !r.scalarTagged("!!int") || r.node.Decode(p) != nil {
				return bad()
			}
			return nil
		}
		v, err := strconv.Atoi(strings.TrimSpace(r.text))
		if err != nil {
			return bad()
		}
		*p = v
	case *bool:
		if r.node != nil {
			if !r.scalarTagged("!!bool") || r.node.Decode(p) != nil {
				return bad()
			}
			return nil
		}
		v, err := strconv.ParseBool(strings.TrimSpace(r.text))
		if err != nil {
			return bad()
		}
		*p = v
	case *string:
		if r.node != nil {
			if !r.scalarTagged("!!str") {
				return bad()
			}
			*p = r.node.Value
			return nil
		}
		*p = r.text
	}
	return nil
}

func (r rawValue) scalarTagged(tag string) bool {
	return r.node.Kind == yaml.ScalarNode && r.node.ShortTag() == tag
}

// describe renders the raw value for an error message.
func (r rawValue) describe() string {
	if r.node == nil {
		return strconv.Quote(r.text)
	}
	switch r.node.Kind {
	case yaml.MappingNode:
		return "a mapping"
	case yaml.SequenceNode:
		return "a list"
	}
	if r.node.ShortTag() == "!!str" {
		return strconv.Quote(r.node.Value)
	}
	return r.node.Value
}

// fromEnv collects SPECWAVE_* variables. Reserved names (ReservedEnv) are
// skipped silently, other unknown names warn; empty values count as unset.
func fromEnv(environ []string) (layer, []Warning) {
	l := layer{}
	var warns []Warning
	for _, kv := range environ {
		name, val, ok := strings.Cut(kv, "=")
		if !ok || !strings.HasPrefix(name, envPrefix) || reservedEnv[name] {
			continue
		}
		origin := Origin{Source: SourceEnv, Name: name}
		d, known := defByEnv[name]
		if !known {
			warns = append(warns, Warning{Key: name, Origin: origin, Suggest: suggestEnv(name)})
			continue
		}
		if val == "" {
			delete(l, d.key)
			continue
		}
		l[d.key] = rawValue{text: val, origin: origin}
	}
	return l, warns
}

func fromFlags(flags []Flag) (layer, error) {
	l := layer{}
	for _, f := range flags {
		if _, ok := defByKey[f.Key]; !ok {
			return nil, fmt.Errorf("flag %s maps to unknown configuration key %q", f.Name, f.Key)
		}
		l[f.Key] = rawValue{text: f.Value, origin: Origin{Source: SourceFlag, Name: f.Name}}
	}
	return l, nil
}

// readFile parses one config file into a layer. A missing file is an empty
// layer. Keys may be nested ("approval: {hold_seconds: 60}") or dotted
// ("approval.hold_seconds: 60"); a null value counts as unset.
func readFile(path string, src Source) (layer, []Warning, error) {
	label := string(src) + " file " + path
	f, err := os.Open(path)
	if errors.Is(err, fs.ErrNotExist) {
		return layer{}, nil, nil
	}
	if err != nil {
		return nil, nil, fmt.Errorf("read %s: %w", label, err)
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxFileSize+1))
	if err != nil {
		return nil, nil, fmt.Errorf("read %s: %w", label, err)
	}
	if len(data) > maxFileSize {
		return nil, nil, fmt.Errorf("read %s: larger than %d bytes", label, maxFileSize)
	}
	var doc yaml.Node
	if err := yaml.Unmarshal(data, &doc); err != nil {
		return nil, nil, fmt.Errorf("parse %s: %v", label, err)
	}
	p := fileParser{src: src, path: path, label: label, l: layer{}}
	if len(doc.Content) == 0 {
		return p.l, nil, nil // empty or comments only
	}
	root := doc.Content[0]
	switch {
	case root.Kind == yaml.ScalarNode && root.ShortTag() == "!!null":
		return p.l, nil, nil
	case root.Kind != yaml.MappingNode:
		return nil, nil, fmt.Errorf("parse %s, line %d: the top level must be a mapping of keys to values", label, root.Line)
	}
	if err := p.walk(root, ""); err != nil {
		return nil, p.warns, err
	}
	return p.l, p.warns, nil
}

type fileParser struct {
	src   Source
	path  string
	label string
	l     layer
	warns []Warning
}

func (p *fileParser) origin(line int) Origin {
	return Origin{Source: p.src, Name: p.path, Line: line}
}

func (p *fileParser) walk(m *yaml.Node, prefix string) error {
	for i := 0; i+1 < len(m.Content); i += 2 {
		kn, vn := m.Content[i], m.Content[i+1]
		if kn.Kind != yaml.ScalarNode {
			return fmt.Errorf("parse %s, line %d: keys must be plain names", p.label, kn.Line)
		}
		key := kn.Value
		if prefix != "" {
			key = prefix + "." + key
		}
		if vn.Kind == yaml.AliasNode {
			if vn.Alias == nil || vn.Alias.Kind != yaml.ScalarNode {
				return fmt.Errorf("parse %s, line %d: %s: only aliases of plain values are supported", p.label, vn.Line, key)
			}
			vn = vn.Alias
		}
		isNull := vn.Kind == yaml.ScalarNode && vn.ShortTag() == "!!null"
		_, known := defByKey[key]
		switch {
		case known:
			if isNull {
				continue
			}
			if prev, dup := p.l[key]; dup {
				return fmt.Errorf("parse %s, line %d: %s is already set on line %d", p.label, kn.Line, key, prev.origin.Line)
			}
			p.l[key] = rawValue{node: vn, origin: p.origin(kn.Line)}
		case vn.Kind == yaml.MappingNode:
			if err := p.walk(vn, key); err != nil {
				return err
			}
		case sections[key]:
			if !isNull {
				return fmt.Errorf("parse %s, line %d: %s must be a mapping of its keys, e.g. %s", p.label, kn.Line, key, firstKeyIn(key))
			}
		default:
			p.warns = append(p.warns, Warning{Key: key, Origin: p.origin(kn.Line), Suggest: suggestKey(key)})
		}
	}
	return nil
}

func firstKeyIn(section string) string {
	for _, d := range defs {
		if strings.HasPrefix(d.key, section+".") {
			return d.key
		}
	}
	return section
}

// suggestKey returns the known key closest to an unknown one, if any is
// within two edits.
func suggestKey(key string) string {
	best, bestDist := "", 3
	for _, d := range defs {
		if dist := editDistance(key, d.key); dist < bestDist {
			best, bestDist = d.key, dist
		}
	}
	return best
}

func suggestEnv(name string) string {
	best, bestDist := "", 3
	for env := range defByEnv {
		if dist := editDistance(name, env); dist < bestDist || (dist == bestDist && env < best) {
			best, bestDist = env, dist
		}
	}
	return best
}

// editDistance is the Levenshtein distance between a and b, by byte.
func editDistance(a, b string) int {
	prev := make([]int, len(b)+1)
	cur := make([]int, len(b)+1)
	for j := range prev {
		prev[j] = j
	}
	for i := 1; i <= len(a); i++ {
		cur[0] = i
		for j := 1; j <= len(b); j++ {
			cost := 1
			if a[i-1] == b[j-1] {
				cost = 0
			}
			cur[j] = min(prev[j]+1, cur[j-1]+1, prev[j-1]+cost)
		}
		prev, cur = cur, prev
	}
	return prev[len(b)]
}
