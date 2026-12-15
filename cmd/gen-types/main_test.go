package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The frontend's types must match what the handlers send.
func TestGeneratedTypesAreUpToDate(t *testing.T) {
	path := filepath.Join("..", "..", filepath.FromSlash(OutputPath))
	onDisk, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("reading generated types: %v", err)
	}
	normalize := func(s string) string { return strings.ReplaceAll(s, "\r\n", "\n") }
	if normalize(string(onDisk)) != normalize(Generate()) {
		t.Errorf("%s is out of date; run: go run ./cmd/gen-types", OutputPath)
	}
}

func TestGenerate(t *testing.T) {
	out := Generate()
	for _, want := range []string{
		"export type ChangeType = 'baseline' | 'created' | 'modified' | 'moved' | 'deleted' | 'restored';",
		"export interface ADObject {",
		"  naming_context: string;",
		"  deleted_at?: string;",     // omitempty is optional
		"  change_type: ChangeType;", // ts tag replaces the type
		"  gap?: PollGap;",           // omitempty pointer
		"  ace: ACEInfoDTO | null;",  // pointer without omitempty
		"  versions: Version[];",     // slice of structs
		"  old_value?: string[];",
		"export interface PollGap {", // referenced types are generated
	} {
		if !strings.Contains(out, want) {
			t.Errorf("generated types do not contain %q", want)
		}
	}
}
