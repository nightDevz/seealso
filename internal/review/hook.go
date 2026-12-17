package review

import (
	"bufio"
	"bytes"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
)

// The server runs git's own receive-pack for pushes, with a pre-receive hook
// that runs the server binary again in this mode. The hook sees the pushed
// commits before they are accepted, and refuses a push to the main branch
// that changes reviewed paths the pusher may not change alone.
//
// The server tells the hook who is pushing through the environment.
const (
	EnvBinary = "SEEALSO_BIN"          // the server binary, which the hook script runs
	EnvEmail  = "SEEALSO_PUSHER_EMAIL" // who is pushing
	EnvAdmin  = "SEEALSO_PUSHER_ADMIN" // "1" if they administer the workspace
	// EnvOwnProposals lists, comma-separated, the branches of the open proposals
	// the pusher opened: the only proposal branches they may push to, unless
	// they administer the workspace.
	EnvOwnProposals = "SEEALSO_PUSHER_PROPOSALS"
	HookArg         = "git-hook" // seealso git-hook pre-receive
)

// ProposeBranchPrefix is where a push goes to become a proposal.
const ProposeBranchPrefix = "propose/"

// ProposalBranchPrefix is where open proposals keep their changes (proposals/<number>).
const ProposalBranchPrefix = "proposals/"

// HookScript is the pre-receive hook. It only hands over to the binary.
const HookScript = "#!/bin/sh\nexec \"$" + EnvBinary + "\" " + HookArg + " pre-receive\n"

const zero = "0000000000000000000000000000000000000000"

// RunHook is the hook's main function. It runs in the repository, with git's
// environment, which lets it see the pushed objects before they are accepted.
func RunHook(args []string, stdin io.Reader, stderr io.Writer) int {
	if len(args) < 1 || args[0] != "pre-receive" {
		fmt.Fprintln(stderr, "seealso: unknown git hook")
		return 1
	}
	person := Person{Email: os.Getenv(EnvEmail), Admin: os.Getenv(EnvAdmin) == "1"}
	own := map[string]bool{}
	for _, b := range strings.Split(os.Getenv(EnvOwnProposals), ",") {
		own["refs/heads/"+b] = true
	}
	sc := bufio.NewScanner(stdin)
	refused := false
	for sc.Scan() {
		f := strings.Fields(sc.Text())
		// A proposal counts its author's approval, so only its author (or an
		// administrator) may add to it: anyone else could slip changes past review.
		if len(f) == 3 && strings.HasPrefix(f[2], "refs/heads/"+ProposalBranchPrefix) && !person.Admin && !own[f[2]] {
			refused = true
			fmt.Fprintf(stderr, "\nSeeAlso: %s belongs to a proposal someone else opened, so only they can push to it.\n", strings.TrimPrefix(f[2], "refs/heads/"))
			fmt.Fprintln(stderr, "Push your changes as a proposal of your own instead:")
			fmt.Fprintln(stderr, "  git push origin HEAD:"+ProposeBranchPrefix+"<short-name>")
			fmt.Fprintln(stderr, "")
			continue
		}
		if len(f) != 3 || f[2] != "refs/heads/main" || f[1] == zero {
			continue // other branches are proposals or drafts; deleting main is refused by git itself
		}
		unmet, err := checkPush(f[0], f[1], person)
		if err != nil {
			fmt.Fprintf(stderr, "SeeAlso could not check this push for review: %v\n", err)
			return 1
		}
		if len(unmet) > 0 {
			refused = true
			fmt.Fprintln(stderr, "")
			fmt.Fprintln(stderr, "SeeAlso: these changes need a reviewer's approval before they reach main:")
			for _, u := range unmet {
				fmt.Fprintf(stderr, "  %s: %s\n", u.Path, u.Describe())
			}
			fmt.Fprintln(stderr, "")
			fmt.Fprintln(stderr, "Push them as a proposal instead, and the reviewers will see it under Proposals:")
			fmt.Fprintln(stderr, "  git push origin HEAD:"+ProposeBranchPrefix+"<short-name>")
			fmt.Fprintln(stderr, "")
		}
	}
	if refused {
		return 1
	}
	return 0
}

// checkPush compares old and new main. The rules are read from the old main:
// a push cannot loosen the rules that judge it.
func checkPush(old, new string, p Person) ([]Requirement, error) {
	var rules Rules
	var paths []string
	if old == zero {
		out, err := git("ls-tree", "-r", "-z", "--name-only", new)
		if err != nil {
			return nil, err
		}
		paths = splitZ(out)
	} else {
		if src, err := git("show", old+":"+File); err == nil {
			rules = Parse(src)
		}
		out, err := git("diff", "--name-only", "--no-renames", "-z", old, new)
		if err != nil {
			return nil, err
		}
		paths = splitZ(out)
	}
	return Unmet(rules.Required(paths), p), nil
}

// git runs with the hook's environment as it is: in a pre-receive hook the
// pushed objects are only visible through the variables git sets.
func git(args ...string) ([]byte, error) {
	cmd := exec.Command("git", args...)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("git %s: %v: %s", args[0], err, strings.TrimSpace(stderr.String()))
	}
	return out, nil
}

func splitZ(b []byte) []string {
	var out []string
	for _, s := range strings.Split(string(b), "\x00") {
		if s != "" {
			out = append(out, s)
		}
	}
	return out
}
