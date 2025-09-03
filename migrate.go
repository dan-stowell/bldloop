package main

import (
	"crypto/rand"
	"flag"
	"fmt"
	"math/big"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"strings"
	"time"
)

func main() {
	// Normalize GNU-style --cd for the standard library flag parser.
	for i, a := range os.Args {
		if a == "--cd" {
			os.Args[i] = "-cd"
		} else if strings.HasPrefix(a, "--cd=") {
			os.Args[i] = "-cd=" + strings.TrimPrefix(a, "--cd=")
		}
	}
	cd := flag.String("cd", ".", "working directory to use instead of current directory")
	flag.Parse()

	repoDir, err := repoDirName(*cd)
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		os.Exit(1)
	}

	username := currentUsername()
	timestamp := time.Now().Format("20060102H15")

	for _, name := range agentNames {
		word := randomWord()
		fmt.Printf("%s-%s-%s-%s-%s\n", repoDir, username, timestamp, word, name)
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

func randomWord() string {
	n := len(words3or4)
	if n == 0 {
		return "rand"
	}
	max := big.NewInt(int64(n))
	i, err := rand.Int(rand.Reader, max)
	if err != nil {
		return "rand"
	}
	return words3or4[i.Int64()]
}

// Hardcoded list of agent names to iterate over.
var agentNames = []string{
	"aider",
	"claude",
	"cursor",
	"github-copilot",
	"openai-gpt4o",
	"openai-o3",
	"tabnine",
	"windsurf",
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
