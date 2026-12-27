package keel

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

var (
	pinnedAction = regexp.MustCompile(`^(\./|[\w.-]+/[\w./-]+@[0-9a-f]{40}\s+# v\d)`)
	workflowKey  = regexp.MustCompile(`^(- +)?["']?(uses|run)["']?\s*:\s*(.*)`)
	permissions  = regexp.MustCompile(`(?m)^permissions:`)
)

// workflowProblems reports actions not pinned to a full commit (a tag such as
// v4 can be moved to other code), expressions pasted into a shell script
// (pass the value through env instead), and missing default permissions.
func workflowProblems(text string) []string {
	var found []string
	if !permissions.MatchString(text) {
		found = append(found, "no top-level permissions")
	}
	scriptIndent := -1
	for i, line := range strings.Split(text, "\n") {
		body := strings.TrimLeft(line, " ")
		indent := len(line) - len(body)
		if scriptIndent >= 0 && body != "" && indent <= scriptIndent {
			scriptIndent = -1
		}
		if key := workflowKey.FindStringSubmatch(body); scriptIndent < 0 && key != nil {
			if key[2] == "run" {
				scriptIndent = indent + len(key[1])
			} else if !pinnedAction.MatchString(key[3]) {
				found = append(found, fmt.Sprintf("line %d: action not pinned to a commit: %s", i+1, key[3]))
			}
		}
		if scriptIndent >= 0 && strings.Contains(line, "${{") {
			found = append(found, fmt.Sprintf("line %d: expression inside a run script", i+1))
		}
	}
	return found
}

func TestWorkflowFiles(t *testing.T) {
	files, err := filepath.Glob(".github/workflows/*.y*ml")
	if err != nil || len(files) == 0 {
		t.Fatalf("no workflow files: %v", err)
	}
	for _, file := range files {
		text, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		for _, problem := range workflowProblems(string(text)) {
			t.Errorf("%s: %s", file, problem)
		}
	}
	bad := "steps:\n  - uses: actions/checkout@v4\n  - run: |\n      echo ${{ inputs.ref }}\n    env:\n      OK: ${{ inputs.ref }}\n"
	if got := workflowProblems(bad); len(got) != 3 {
		t.Fatalf("the check found %q", got)
	}
}
