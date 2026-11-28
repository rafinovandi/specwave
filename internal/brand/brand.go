// Package brand holds the product name as a single constant (TRD R6).
//
// The binary name, the runtime directory, and user-facing messages all
// derive from Name, so the working name can change in one place before the
// first npm publish. The Makefile's NAME variable is the only other copy.
package brand

// Name is the binary, package, and command name.
const Name = "specwave"

// DirName is the per-project runtime directory, created in the project root.
const DirName = "." + Name
