package provider_test

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// Decision D6: the provider opens proposals; only a person accepts, approves, publishes or
// activates a policy, in the Decionis workspace. This holds the provider's code to that.
func TestTheProviderCallsNothingThatAcceptsOrActivates(t *testing.T) {
	forbidden := map[string]*regexp.Regexp{
		"the proposal decision route": regexp.MustCompile(`external-proposals|/decisions\b`),
		"an accept or approve action": regexp.MustCompile(`"(ACCEPT|APPROVE|ACTIVATE|PUBLISH)"`),
		"a review request":            regexp.MustCompile(`requestReview|request-review|review-request`),
		"a lifecycle route":           regexp.MustCompile(`/(activate|publish|approve|approvals|releases|promote)\b`),
		"another worktool operation":  regexp.MustCompile(`worktoolOperation = "(\w+)"`),
	}
	comment := regexp.MustCompile(`(?m)^\s*//.*$`)
	operations := []string{}
	err := filepath.WalkDir("../..", func(path string, entry os.DirEntry, err error) error {
		if err != nil || entry.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return err
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		code := comment.ReplaceAllString(string(raw), "")
		for what, pattern := range forbidden {
			if what == "another worktool operation" {
				for _, match := range pattern.FindAllStringSubmatch(code, -1) {
					operations = append(operations, match[1])
				}
				continue
			}
			if strings.Contains(path, "fakedecionis") {
				continue
			}
			if pattern.MatchString(code) {
				t.Errorf("%s calls %s", path, what)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(operations, ",") != "read,propose" {
		t.Fatalf("worktool operations: %v", operations)
	}
}
