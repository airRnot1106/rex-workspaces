// rex-workspaces makes Git worktrees for the Rex plugin of the same name, keeps
// what it knows about each, and removes one whose work is over once all of it
// is kept elsewhere in Git. It knows nothing of Rex: the plugin tells it which
// tab a worktree is open in.
package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"runtime/debug"
	"strconv"
	"strings"
	"time"

	"github.com/babarot/rex-workspaces/internal/watch"
	"github.com/babarot/rex-workspaces/internal/workspace"
)

// Stamped by -ldflags (scripts/ldflags.sh, .goreleaser.yaml, flake.nix). A
// build without them, such as go install, takes them from the build info, so
// that a watcher of another build is still told apart.
var (
	Version  = "unset"
	Revision = "unset"
)

func init() {
	info, ok := debug.ReadBuildInfo()
	if !ok {
		return
	}
	if Version == "unset" && info.Main.Version != "" && info.Main.Version != "(devel)" {
		Version = info.Main.Version
	}
	if Revision == "unset" {
		for _, s := range info.Settings {
			if s.Key == "vcs.revision" && len(s.Value) >= 7 {
				Revision = s.Value[:7]
			}
		}
	}
}

// Exit codes the plugin acts on
const (
	exitError  = 1
	exitUsage  = 2
	exitTaken  = 3 // create: try again with another ID
	exitBusy   = 4 // create, reopen: another tab is being opened for it
	exitNotOur = 5 // check, done, cancel: the mark is no longer this operation's
	exitProto  = 6 // the plugin speaks another protocol than this CLI
)

// protocol is the version of what the plugin and this CLI agree on: the
// commands, their flags, what they print and the exit codes. The plugin puts
// --protocol and its own number before the command, and a CLI of another
// number refuses before it reads anything else, so a command or flag it does
// not know can't fail first. The numbers must be equal, so raise it when any
// of that changes, a flag the plugin starts to pass included;
// testdata/protocol.golden is a reminder for part of it.
//
// A call without --protocol is not checked: the watcher started by this CLI,
// someone trying it by hand, and the plugin of v0.1.0, which predates it. That
// plugin speaks protocol 1. When the number first goes past 1, either refuse
// calls without --protocol (and pass it from spawn and the tests), or rename
// what changes so that plugin fails on it as a usage error.
const protocol = 1

const usage = `Usage: rex-workspaces <command> [options]

Commands:
  where    Say where a worktree goes, picking a free ID when none is given
  create   Make a worktree on a new branch, and mark it as being opened
  reopen   Mark an existing worktree as being opened
  check    Say whether a worktree is still being opened by an operation
  done     Record the tab an operation opened a worktree in
  cancel   Take away an operation's mark, when no tab was made
  judge    Say whether a worktree may be removed, and why not
  reclaim  Remove a worktree whose work is all elsewhere, or record why not
  list     List a repository's worktrees with what is known of each
  watch    Follow a Rex session's tabs, and reclaim a worktree when its tab is closed
  version  Print the version

Results are printed as JSON. Run rex-workspaces <command> -h for its options.
`

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

type strings_ []string

func (s *strings_) String() string     { return strings.Join(*s, ",") }
func (s *strings_) Set(v string) error { *s = append(*s, v); return nil }

func run(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" || args[0] == "help" {
		fmt.Fprint(stderr, usage)
		if len(args) == 0 {
			return exitUsage
		}
		return 0
	}
	if args[0] == "--protocol" {
		if len(args) < 3 {
			fmt.Fprint(stderr, usage)
			return exitUsage
		}
		if args[1] != strconv.Itoa(protocol) {
			fmt.Fprintf(stderr, "rex-workspaces: the plugin speaks protocol %s; this CLI (%s %s) speaks protocol %d\n",
				args[1], Version, Revision, protocol)
			return exitProto
		}
		args = args[2:]
	}
	cmd, args := args[0], args[1:]
	fs := flag.NewFlagSet("rex-workspaces "+cmd, flag.ContinueOnError)
	fs.SetOutput(stderr)
	var (
		dir      = fs.String("C", ".", "a directory in the repository")
		root     = fs.String("root", "", "the directory worktrees go in, as <root>/<owner>/<repo>/<id>")
		id       = fs.String("id", "", "the worktree's ID, also its directory and branch name")
		base     = fs.String("base", "HEAD", "what the new branch starts from")
		label    = fs.String("label", "", "the name shown for the worktree")
		path     = fs.String("path", "", "the worktree")
		op       = fs.String("op", "", "the operation that is opening the worktree")
		tab      = fs.String("tab", "", "the Rex window")
		session  = fs.String("session", "", "the Rex session of the window")
		instance = fs.String("instance", "", "the Rex server's instance ID")
		wait     = fs.Duration("wait", 0, "how long to wait for the processes in it to end")
		detach   = fs.Bool("detach", false, "watch: start a watcher in the background unless one of this version runs")
		rexBin   = fs.String("rex", "", "watch: the rex command (default: rex from PATH, else the Rex server running this)")
		rexSrv   = fs.String("rex-server", "", "watch: the Rex server, when not the default one")
		seen     = fs.String("seen", "", "watch --detach: wait until the watcher has seen this tab")
		ttys     strings_
	)
	fs.Var(&ttys, "ignore-tty", "a terminal whose processes are leaving with the tab (repeatable)")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return exitUsage
	}

	out := func(v any) int {
		enc := json.NewEncoder(stdout)
		if err := enc.Encode(v); err != nil {
			return fail(stderr, err)
		}
		return 0
	}
	need := func(names ...string) error {
		for _, n := range names {
			if fs.Lookup(n).Value.String() == "" {
				return usageError{fmt.Sprintf("%s needs --%s", cmd, n)}
			}
		}
		return nil
	}
	load := func(names ...string) (*workspace.Worktree, error) {
		if err := need(append([]string{"path"}, names...)...); err != nil {
			return nil, err
		}
		return workspace.Load(*path)
	}

	var err error
	switch cmd {
	case "version":
		fmt.Fprintf(stdout, "rex-workspaces %s (%s), protocol %d\n", Version, Revision, protocol)
		return 0
	case "where", "create":
		var repo *workspace.Repo
		if err = need("root"); err == nil {
			repo, err = workspace.FindRepo(*dir)
		}
		if err != nil {
			break
		}
		if cmd == "where" {
			var p *workspace.Place
			if p, err = repo.Where(*root, *id); err == nil {
				return out(p)
			}
			break
		}
		if err = need("id"); err != nil {
			break
		}
		var o *workspace.Opened
		if o, err = repo.Create(*root, *id, *base, *label); err == nil {
			return out(o)
		}
	case "reopen":
		var w *workspace.Worktree
		if w, err = load(); err == nil {
			var o *workspace.Opened
			if o, err = w.Reopen(); err == nil {
				return out(o)
			}
		}
	case "check", "done", "cancel":
		var w *workspace.Worktree
		if w, err = load("op"); err != nil {
			break
		}
		switch cmd {
		case "check":
			err = w.Check(*op)
		case "done":
			if err = need("tab"); err == nil {
				err = w.Done(*op, workspace.Tab{Window: *tab, Session: *session, Instance: *instance})
			}
		case "cancel":
			err = w.Cancel(*op)
		}
		if err == nil {
			return out(map[string]bool{"ok": true})
		}
	case "judge":
		var w *workspace.Worktree
		if w, err = load(); err == nil {
			var v workspace.Verdict
			if v, err = w.Judge(workspace.JudgeOptions{IgnoreTTYs: ttys, Wait: *wait}); err == nil {
				return out(v)
			}
		}
	case "reclaim":
		var w *workspace.Worktree
		if len(ttys) > 0 {
			err = usageError{"reclaim takes no --ignore-tty: once the tab is closed, every process in the worktree counts"}
			break
		}
		if w, err = load(); err == nil {
			var r workspace.Reclaimed
			if r, err = w.Reclaim(workspace.ReclaimOptions{Wait: *wait, Tab: *tab}); err == nil {
				return out(r)
			}
		}
	case "watch":
		var repo *workspace.Repo
		if err = need("session"); err == nil {
			repo, err = workspace.FindRepo(*dir)
		}
		if err != nil {
			break
		}
		if *wait == 0 {
			*wait = 10 * time.Second
		}
		if *rexBin == "" {
			*rexBin = watch.FindRex()
		}
		o := watch.Options{Repo: repo, Session: *session, Rex: watch.CLI{Bin: *rexBin, Server: *rexSrv},
			Version: Version + " " + Revision, Wait: *wait}
		if *detach {
			var started bool
			if started, err = watch.Ensure(o); err == nil && *seen != "" {
				err = watch.WaitSeen(o, *seen, 15*time.Second)
			}
			if err == nil {
				return out(map[string]bool{"started": started})
			}
			break
		}
		if err = watch.Serve(o); err == nil {
			return 0
		}
	case "list":
		var repo *workspace.Repo
		if repo, err = workspace.FindRepo(*dir); err == nil {
			var list []workspace.Entry
			if list, err = repo.List(); err == nil {
				if list == nil {
					list = []workspace.Entry{}
				}
				return out(map[string]any{"root": repo.Root, "repo": repo.Slug, "worktrees": list})
			}
		}
	default:
		fmt.Fprintf(stderr, "rex-workspaces: unknown command %q\n\n%s", cmd, usage)
		return exitUsage
	}
	return fail(stderr, err)
}

type usageError struct{ msg string }

func (e usageError) Error() string { return e.msg }

func fail(stderr io.Writer, err error) int {
	fmt.Fprintf(stderr, "rex-workspaces: %v\n", err)
	var ue usageError
	switch {
	case errors.As(err, &ue):
		return exitUsage
	case errors.Is(err, workspace.ErrTaken):
		return exitTaken
	case errors.Is(err, workspace.ErrBusy):
		return exitBusy
	case errors.Is(err, workspace.ErrNotOurs):
		return exitNotOur
	}
	return exitError
}
