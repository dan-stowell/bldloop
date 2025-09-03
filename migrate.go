package main

import (
	"bufio"
	"crypto/rand"
	"flag"
	"fmt"
	"io"
	"math/big"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

const planPrompt = `
Please write a plan for migrating this project to use Bazel for building and testing (alongside the current  build) in  MIGRATION.md. Write a list of concrete steps that a coding agent could take. Each step should make the minimum changes necessary to achieve its goal. Along with each concrete step, include the Bazel targets that you  expect to build successfully and Bazel test targets you expect to run successfully after the step has been completed. Use bzlmod. Use Bazel 8.3.1. Do not create a WORKSPACE file. The first step should build an actual target in the project, no matter how small. Once you have written the plan to MIGRATION.md, please commit your work with a concise commit message.
`

const commitPrompt = `
If the git repo has any uncommitted work, please commit it with a concise message. If some of the dirty or untracked files should be ignored, please add them to .gitignore and commit that with a concise message.
`

const nextStepPrompt = `
Please determine where you are in the Bazel migration plan in MIGRATION.md and implement the next step. Run any bazel commands you see fit to check your work. Once you have specific targets working, run ‘bazel query //…’ and ‘bazel build //…’ to valid all targets are visible and will build. Once you are confident in your changes, please commit them with a concise message.
`

func main() {
	// Normalize GNU-style --cd for the standard library flag parser.
	for i, a := range os.Args {
		if a == "--cd" {
			os.Args[i] = "-cd"
		} else if strings.HasPrefix(a, "--cd=") {
			os.Args[i] = "-cd=" + strings.TrimPrefix(a, "--cd=")
		} else if a == "--worktree-dir" {
			os.Args[i] = "-worktree-dir"
		} else if strings.HasPrefix(a, "--worktree-dir=") {
			os.Args[i] = "-worktree-dir=" + strings.TrimPrefix(a, "--worktree-dir=")
		} else if a == "--steps" {
			os.Args[i] = "-steps"
		} else if strings.HasPrefix(a, "--steps=") {
			os.Args[i] = "-steps=" + strings.TrimPrefix(a, "--steps=")
		}
	}
	home := strings.TrimSpace(os.Getenv("HOME"))
	if home == "" {
		if h, err := os.UserHomeDir(); err == nil && h != "" {
			home = h
		}
	}
	if home == "" {
		home = "."
	}
	defaultWorktree := filepath.Join(home, "worktree")

	cd := flag.String("cd", ".", "working directory to use instead of current directory")
	worktreeDir := flag.String("worktree-dir", defaultWorktree, "worktree directory")
	steps := flag.Int("steps", 3, "number of commit/next-step cycles to run per agent")
	flag.Parse()

	// Ensure absolute base worktree dir and that it exists.
	absWorktreeBase := *worktreeDir
	if !filepath.IsAbs(absWorktreeBase) {
		if p, err := filepath.Abs(absWorktreeBase); err == nil {
			absWorktreeBase = p
		}
	}
	if err := os.MkdirAll(absWorktreeBase, 0755); err != nil {
		fmt.Fprintf(os.Stderr, "error creating worktree base dir: %v\n", err)
		os.Exit(1)
	}

	repoDir, err := repoDirName(*cd)
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		os.Exit(1)
	}

	username := currentUsername()
	timestamp := time.Now().Format("20060102H15")

	// Gather agent names in deterministic order.
	names := make([]string, 0, len(agentArgs))
	for name := range agentArgs {
		names = append(names, name)
	}
	sort.Strings(names)

	worktrees := make(map[string]string, len(names))

	for _, name := range names {
		word := randomWord()
		branch := fmt.Sprintf("%s-%s-%s-%s-%s", repoDir, username, timestamp, word, name)
		worktreePath := filepath.Join(absWorktreeBase, branch)

		cmd := exec.Command("git", "worktree", "add", "-b", branch, worktreePath)
		cmd.Dir = *cd
		if out, err := cmd.CombinedOutput(); err != nil {
			fmt.Fprintf(os.Stderr, "git worktree add failed for %s: %v\n%s", branch, err, string(out))
			os.Exit(1)
		}
		worktrees[name] = worktreePath
		fmt.Println(worktreePath)
	}

	// Invoke each agent in its worktree in parallel: first with planPrompt, then steps cycles of commitPrompt and nextStepPrompt.
	var wg sync.WaitGroup
	errCh := make(chan error, len(names))

	for _, name := range names {
		name := name
		args := agentArgs[name]
		dir := worktrees[name]

		wg.Add(1)
		go func() {
			defer wg.Done()

			if err := runAgentInDir(name, args, dir, planPrompt); err != nil {
				errCh <- fmt.Errorf("%s plan: %w", name, err)
				return
			}
			for i := 0; i < *steps; i++ {
				if err := runAgentInDir(name, args, dir, commitPrompt); err != nil {
					errCh <- fmt.Errorf("%s commit: %w", name, err)
					return
				}
				if err := runAgentInDir(name, args, dir, nextStepPrompt); err != nil {
					errCh <- fmt.Errorf("%s next: %w", name, err)
					return
				}
			}
		}()
	}

	wg.Wait()
	close(errCh)
	if len(errCh) > 0 {
		os.Exit(1)
	}
}

	// repoDirName returns the sanitized base directory name of the git repository at workingDir.
func repoDirName(workingDir string) (string, error) {
	cmd := exec.Command("git", "rev-parse", "--show-toplevel")
	if workingDir == "" {
		workingDir = "."
	}
	cmd.Dir = workingDir
	out, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("not a git repository (or no git available)")
	}
	top := strings.TrimSpace(string(out))
	base := filepath.Base(top)
	return sanitize(base), nil
}

func currentUsername() string {
	if u := strings.TrimSpace(os.Getenv("USER")); u != "" {
		return sanitize(strings.ToLower(u))
	}
	if cu, err := user.Current(); err == nil && cu != nil && cu.Username != "" {
		return sanitize(strings.ToLower(cu.Username))
	}
	return "unknown"
}

// sanitize converts s to a safe git-branch-friendly token:
// - lowercase
// - allows only [a-z0-9._-]
// - replaces any other character with '-'
func sanitize(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(s) {
		if (r >= 'a' && r <= 'z') ||
			(r >= '0' && r <= '9') ||
			r == '.' || r == '_' || r == '-' {
			b.WriteRune(r)
		} else {
			b.WriteByte('-')
		}
	}
	// Collapse consecutive '-' to a single '-' for neatness.
	str := b.String()
	str = strings.Trim(str, "-")
	str = strings.Join(strings.FieldsFunc(str, func(r rune) bool { return r == '-' }), "-")
	return str
}

func isAlphaASCII(s string) bool {
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !((c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z')) {
			return false
		}
	}
	return true
}

func randomWord() string {
	const dictPath = "/usr/share/dict/words"

	f, err := os.Open(dictPath)
	if err == nil {
		defer f.Close()
		scanner := bufio.NewScanner(f)
		// Allow long lines; dictionary files can contain long entries.
		scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)

		var chosen string
		var seen int64 // number of eligible words seen so far

		for scanner.Scan() {
			w := strings.TrimSpace(scanner.Text())
			if len(w) < 3 || len(w) > 4 {
				continue
			}
			if !isAlphaASCII(w) {
				continue
			}
			// Lowercase for consistency.
			w = strings.ToLower(w)

			seen++
			// Reservoir sampling: replace chosen with probability 1/seen.
			r, rerr := rand.Int(rand.Reader, big.NewInt(seen))
			if rerr != nil {
				continue
			}
			if r.Int64() == 0 {
				chosen = w
			}
		}
		if err := scanner.Err(); err == nil && chosen != "" {
			return chosen
		}
	}

	// Fallback to built-in list if dictionary could not be read or no eligible words found.
	n := len(words3or4)
	if n == 0 {
		return "rand"
	}
	i, err := rand.Int(rand.Reader, big.NewInt(int64(n)))
	if err != nil {
		return "rand"
	}
	return words3or4[i.Int64()]
}

func ts() string {
	return time.Now().UTC().Format("2006-01-02T15:04:05Z")
}

func logEvent(agent, msg string) {
	fmt.Printf("${%s} ${%s} %s\n", ts(), agent, strings.TrimRight(msg, "\n"))
}

func prefixStream(agent string, r io.Reader) {
	scanner := bufio.NewScanner(r)
	scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for scanner.Scan() {
		logEvent(agent, scanner.Text())
	}
	if err := scanner.Err(); err != nil {
		logEvent(agent, fmt.Sprintf("stream error: %v", err))
	}
}

func runAgentInDir(agent string, args []string, dir string, prompt string) error {
	if len(args) == 0 {
		return fmt.Errorf("no command configured for agent %q", agent)
	}
	cmd := exec.Command(args[0], args[1:]...)
	cmd.Dir = dir
	cmd.Stdin = strings.NewReader(strings.TrimSpace(prompt) + "\n")

	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	stderr, err := cmd.StderrPipe()
	if err != nil {
		return err
	}

	logEvent(agent, fmt.Sprintf("Invoking: %q in %s", strings.Join(args, " "), dir))
	start := time.Now()

	if err := cmd.Start(); err != nil {
		logEvent(agent, fmt.Sprintf("Failed to start: %v", err))
		return err
	}

	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		prefixStream(agent, stdout)
	}()
	go func() {
		defer wg.Done()
		prefixStream(agent, stderr)
	}()

	err = cmd.Wait()
	wg.Wait()

	dur := time.Since(start).Round(time.Millisecond)
	if err != nil {
		logEvent(agent, fmt.Sprintf("Completed with error after %s: %v", dur, err))
		return err
	}
	logEvent(agent, fmt.Sprintf("Completed successfully in %s", dur))
	return nil
}

// Hardcoded map of agent names to CLI args used when invoking commands per agent.
var agentArgs = map[string][]string{
	"codex":  {"codex", "exec"},
	"claude": {"claude", "--print", "--output-format", "stream-json", "--verbose"},
	"gemini": {"gemini", "--prompt"},
}

// 3- or 4-letter words used as a short random token in the branch name.
var words3or4 = []string{
	"able", "ace", "atom", "back", "beta", "blue", "bold", "bolt", "byte",
	"calm", "cast", "chip", "city", "clay", "clip", "code", "cool", "core",
	"dark", "data", "dawn", "demo", "disk", "dock", "done", "door", "edge",
	"fact", "fast", "feed", "file", "fine", "fire", "flux", "fork", "form",
	"free", "from", "gate", "gear", "gift", "gist", "good", "grid", "hack",
	"hard", "head", "help", "hold", "host", "idea", "init", "join", "jump",
	"keep", "kind", "king", "lash", "left", "lens", "lift", "link", "list",
	"load", "lock", "loom", "loop", "made", "main", "make", "mark", "mode",
	"move", "node", "note", "open", "pack", "page", "path", "pick", "ping",
	"pipe", "plan", "port", "push", "quad", "read", "repo", "rise", "road",
	"save", "seed", "ship", "show", "site", "slow", "snap", "soft", "sort",
	"spin", "star", "stay", "test", "time", "tune", "unit", "user", "view",
	"wait", "wake", "wave", "west", "whim", "work",
	"act", "add", "age", "air", "arc", "art", "ash", "ask", "bag", "bar",
	"bat", "bee", "bin", "bit", "bug", "bus", "cat", "cog", "cop", "cup",
	"cut", "day", "dew", "dig", "dim", "dot", "dub", "due", "dug", "ear",
	"eat", "end", "era", "eve", "fin", "fir", "fix", "fog", "fox", "fun",
	"gap", "gel", "gem", "gin", "gym", "guy", "hat", "hop", "hot", "hub",
	"ice", "ink", "jet", "job", "joy", "key", "kid", "lab", "lap", "led",
	"leg", "let", "lid", "lip", "log", "low", "map", "mat", "met", "mix",
	"mom", "net", "new", "nod", "not", "now", "odd", "one", "pad", "pen",
	"pet", "pin", "pit", "pod", "pop", "pot", "put", "ram", "ran", "red",
	"rig", "rod", "row", "rub", "run", "sap", "set", "sin", "sip", "sit",
	"sky", "sun", "tag", "tap", "tar", "tax", "tea", "tin", "tip", "ton",
	"top", "toy", "try", "tub", "win", "wow", "yes", "zen",
}
