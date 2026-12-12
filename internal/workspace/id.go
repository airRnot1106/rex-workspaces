package workspace

import (
	"errors"
	"fmt"
	"math/rand/v2"
	"os"
	"regexp"
	"strings"

	"github.com/babarot/rex-workspaces/internal/git"
)

// Names like rapid-harbor-bf26: the words tell them apart at a glance, the
// hex keeps two from clashing.
var (
	adjectives = []string{"amber", "brave", "calm", "crisp", "eager", "gentle",
		"keen", "lucky", "mellow", "nimble", "quiet", "rapid", "silver", "vivid"}
	nouns = []string{"breeze", "canyon", "cedar", "comet", "falcon", "forest",
		"garden", "harbor", "island", "meadow", "orbit", "pebble", "river", "summit"}
)

func newID() string {
	return fmt.Sprintf("%s-%s-%04x", adjectives[rand.IntN(len(adjectives))],
		nouns[rand.IntN(len(nouns))], rand.IntN(0x10000))
}

var idPattern = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9_.-]*$`)

// CheckID says what is wrong with an ID, which is both a directory name and a
// branch name, or returns nil.
func CheckID(id string) error {
	switch {
	case len(id) > 64:
		return errors.New("an ID has at most 64 characters")
	case !idPattern.MatchString(id) || strings.Contains(id, "..") || strings.HasSuffix(id, ".lock"):
		return fmt.Errorf("%q: an ID has letters, digits, - _ . only", id)
	}
	return nil
}

// taken says whether a new worktree can't use id: its directory or its
// branch is there already.
func (r *Repo) taken(dir, id string) (bool, error) {
	if _, err := os.Lstat(dir + "/" + id); err == nil {
		return true, nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return false, err
	}
	_, err := git.Run(r.Root, "rev-parse", "--verify", "--quiet", "refs/heads/"+id)
	return err == nil, nil
}
