// Command practice runs timed design drills, spoiler-safe fact lookups,
// behavioural drills, and free loopback port allocation.
package main

import (
	"bufio"
	"cmp"
	"context"
	"crypto/rand"
	"errors"
	"flag"
	"fmt"
	"io"
	"math/big"
	"net"
	"os"
	"os/signal"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"
)

var (
	slugRe     = regexp.MustCompile(`^[a-z0-9-]+$`)
	peopleQRe  = regexp.MustCompile(`^###\s+Q0*([1-9][0-9]*)\b(.*)$`)
	nonAlnumRe = regexp.MustCompile(`[^a-z0-9]+`)
	stopWords  = strings.Fields("a an the is are was were be to of in for on at by with about from as or and how what when where why who which do does we our my any there can have has it this that")
)

type designFact struct {
	slug, body string
	aliases    []string
}

type peopleQuestion struct {
	id                         int
	category, slug, head, body string
}

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	os.Exit(run(ctx, os.Args[1:], os.Stdin, os.Stdout, os.Stderr))
}

func resolveDir(rel string) string {
	if st, err := os.Stat(rel); err == nil && st.IsDir() {
		return rel
	}
	return filepath.Join("..", rel)
}

func run(ctx context.Context, args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprintln(stderr, "usage: practice <design|ask|people|freeport> [flags]")
		return 2
	}
	switch args[0] {
	case "design":
		return runDesign(ctx, args[1:], stdin, stdout, stderr)
	case "ask":
		return runAsk(args[1:], stdout, stderr)
	case "people":
		return runPeople(ctx, args[1:], stdin, stdout, stderr)
	case "freeport":
		return runFreeport(args[1:], stdout, stderr)
	default:
		fmt.Fprintf(stderr, "unknown subcommand %q\n", args[0])
		return 2
	}
}

func runFreeport(args []string, stdout, stderr io.Writer) int {
	if len(args) != 1 {
		fmt.Fprintln(stderr, "usage: practice freeport <count>")
		return 2
	}
	n, err := strconv.Atoi(args[0])
	if err != nil || n < 1 || n > 100 {
		fmt.Fprintf(stderr, "invalid port count %q (want 1..100)\n", args[0])
		return 2
	}
	lns, ports := make([]net.Listener, 0, n), make([]int, 0, n)
	defer func() {
		for _, ln := range lns {
			_ = ln.Close()
		}
	}()
	for range n {
		ln, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			fmt.Fprintf(stderr, "allocate port: %v\n", err)
			return 1
		}
		lns, ports = append(lns, ln), append(ports, ln.Addr().(*net.TCPAddr).Port)
	}
	for _, p := range ports {
		fmt.Fprintln(stdout, p)
	}
	return 0
}

func runDesign(ctx context.Context, args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("design", flag.ContinueOnError)
	fs.SetOutput(stderr)
	name := fs.String("name", "", "design slug")
	dir := fs.String("designs-dir", resolveDir("designs"), "designs directory")
	minutes, changeAt, tickMS := fs.Int("minutes", 45, "total minutes"), fs.Int("change-at", 20, "change minute"), fs.Int("tick-ms", 1000, "ms per second")
	if err := fs.Parse(args); err != nil || !slugRe.MatchString(*name) || *minutes < 1 || *changeAt < 0 || *changeAt >= *minutes || *tickMS < 1 {
		fmt.Fprintln(stderr, "invalid design flags or name")
		return 2
	}
	readme, err := os.ReadFile(filepath.Join(*dir, *name, "README.md"))
	if err != nil || strings.Contains(string(readme), "<!-- dayzero:") {
		fmt.Fprintf(stderr, "design %q brief missing or contains dayzero markers\n", *name)
		return 2
	}
	raw, err := os.ReadFile(filepath.Join(*dir, *name, "interviewer.md"))
	if err != nil {
		fmt.Fprintf(stderr, "design %q interviewer.md missing\n", *name)
		return 2
	}
	text := string(raw)
	_, errF := extractMarker(text, "facts")
	changeSec, errC := extractMarker(text, "change")
	scoringSec, errS := extractMarker(text, "scoring")
	if errF != nil || errC != nil || errS != nil {
		fmt.Fprintln(stderr, "invalid interviewer.md: missing or malformed dayzero markers")
		return 2
	}
	fmt.Fprintf(stdout, "%s\n\n---\nTimer: %dm total (requirement change at %dm).\nAsk clarifying questions in another terminal:\n  make design-ask NAME=%s TOPIC=\"<topic>\"\nType \"next\" and press Enter to advance early. Press Ctrl-C to stop without spoilers.\n---\n",
		strings.TrimSpace(string(readme)), *minutes, *changeAt, *name)
	tick, nextCh := time.Duration(*tickMS)*time.Millisecond, startNextReader(ctx, stdin)
	if !waitPhase(ctx, nextCh, *changeAt, tick, stdout) {
		fmt.Fprintln(stdout, "\nSession interrupted. Hidden sections were not revealed.")
		return 130
	}
	fmt.Fprintf(stdout, "\n--- Requirement Change ---\n\n%s\n", changeSec)
	if !waitPhase(ctx, nextCh, *minutes-*changeAt, tick, stdout) {
		fmt.Fprintln(stdout, "\nSession interrupted. Scoring guide was not revealed.")
		return 130
	}
	fmt.Fprintf(stdout, "\n--- Scoring Guide ---\n\n%s\n", scoringSec)
	return 0
}

func runAsk(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("ask", flag.ContinueOnError)
	fs.SetOutput(stderr)
	name, topic := fs.String("name", "", "design slug"), fs.String("topic", "", "topic")
	dir := fs.String("designs-dir", resolveDir("designs"), "designs directory")
	if err := fs.Parse(args); err != nil || !slugRe.MatchString(*name) || strings.TrimSpace(*topic) == "" {
		fmt.Fprintln(stderr, "usage: practice ask -name <slug> -topic <topic>")
		return 2
	}
	raw, err := os.ReadFile(filepath.Join(*dir, *name, "interviewer.md"))
	if err != nil {
		fmt.Fprintf(stderr, "design %q not found\n", *name)
		return 2
	}
	factsBlock, err := extractMarker(string(raw), "facts")
	if err != nil {
		fmt.Fprintf(stderr, "invalid interviewer.md: %v\n", err)
		return 2
	}
	q := strings.TrimSpace(*topic)
	matches := matchFacts(parseFacts(factsBlock), q)
	if len(matches) == 0 {
		fmt.Fprintf(stdout, "No specific fact on %q in the interviewer notes. State a reasonable assumption and keep going.\n", q)
		return 0
	}
	for i, f := range matches {
		if i > 0 {
			fmt.Fprintln(stdout)
		}
		fmt.Fprintf(stdout, "[%s]\n%s\n", f.slug, f.body)
	}
	return 0
}

func runPeople(ctx context.Context, args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("people", flag.ContinueOnError)
	fs.SetOutput(stderr)
	dir := fs.String("people-dir", resolveDir("people"), "people directory")
	cat, idStr := fs.String("category", "", "category"), fs.String("id", "", "question ID")
	minutes, tickMS := fs.Int("minutes", 3, "timer minutes"), fs.Int("tick-ms", 1000, "ms per second")
	if err := fs.Parse(args); err != nil || *minutes < 1 || *tickMS < 1 {
		fmt.Fprintln(stderr, "invalid people flags")
		return 2
	}
	raw, err := os.ReadFile(filepath.Join(*dir, "questions.md"))
	if errors.Is(err, os.ErrNotExist) {
		fmt.Fprintln(stderr, "people/questions.md is not available yet. The behavioural question bank is scheduled after Lab 2.")
		return 2
	}
	if err != nil {
		fmt.Fprintf(stderr, "read people/questions.md: %v\n", err)
		return 1
	}
	wantID := 0
	if *idStr != "" {
		id, err := strconv.Atoi(strings.TrimPrefix(strings.TrimSpace(strings.ToUpper(*idStr)), "Q"))
		if err != nil || id <= 0 {
			fmt.Fprintf(stderr, "invalid question ID %q\n", *idStr)
			return 2
		}
		wantID = id
	}
	wantCat := norm(*cat)
	var pool []peopleQuestion
	for _, q := range parsePeopleQuestions(string(raw)) {
		if (wantID == 0 || q.id == wantID) && (wantCat == "" || norm(q.category) == wantCat || norm(q.slug) == wantCat) {
			pool = append(pool, q)
		}
	}
	if len(pool) == 0 {
		fmt.Fprintln(stderr, "no matching behavioural questions found")
		return 2
	}
	idx := 0
	if len(pool) > 1 {
		n, err := rand.Int(rand.Reader, big.NewInt(int64(len(pool))))
		if err != nil {
			fmt.Fprintf(stderr, "random pick: %v\n", err)
			return 1
		}
		idx = int(n.Int64())
	}
	q := pool[idx]
	fmt.Fprintf(stdout, "Category: %s\nQuestion: Q%02d%s\n\n%s\n\n---\nStory template: people/story-template.md\nTimer: %dm. Type \"next\" and press Enter to finish early. Press Ctrl-C to stop without spoilers.\n---\n",
		q.category, q.id, q.head, q.body, *minutes)
	if !waitPhase(ctx, startNextReader(ctx, stdin), *minutes, time.Duration(*tickMS)*time.Millisecond, stdout) {
		fmt.Fprintln(stdout, "\nSession interrupted. Scoring guide was not revealed.")
		return 130
	}
	scoring, err := os.ReadFile(filepath.Join(*dir, "scoring.md"))
	if err != nil {
		fmt.Fprintf(stderr, "read people/scoring.md: %v\n", err)
		return 1
	}
	fmt.Fprintf(stdout, "\n--- Scoring Guide ---\n\n%s\n", strings.TrimSpace(string(scoring)))
	return 0
}

func extractMarker(content, name string) (string, error) {
	openTag, closeTag := "<!-- dayzero:"+name+" -->", "<!-- /dayzero:"+name+" -->"
	if strings.Count(content, openTag) != 1 || strings.Count(content, closeTag) != 1 {
		return "", fmt.Errorf("expected one %s pair", name)
	}
	s, e := strings.Index(content, openTag), strings.Index(content, closeTag)
	if s >= e {
		return "", fmt.Errorf("malformed %s marker", name)
	}
	return strings.TrimSpace(content[s+len(openTag) : e]), nil
}

func parseFacts(block string) []designFact {
	var facts []designFact
	var cur *designFact
	var lines []string
	flush := func() {
		if cur != nil {
			cur.body = strings.TrimSpace(strings.Join(lines, "\n"))
			facts, cur, lines = append(facts, *cur), nil, nil
		}
	}
	for _, line := range strings.Split(block, "\n") {
		if t := strings.TrimSpace(line); strings.HasPrefix(t, "### topic:") {
			flush()
			slug, rest, _ := strings.Cut(strings.TrimSpace(strings.TrimPrefix(t, "### topic:")), "|")
			f := designFact{slug: strings.TrimSpace(slug)}
			if i := strings.Index(strings.ToLower(rest), "aliases:"); i >= 0 {
				for _, a := range strings.Split(rest[i+8:], ",") {
					if a = strings.TrimSpace(a); a != "" {
						f.aliases = append(f.aliases, a)
					}
				}
			}
			cur = &f
		} else if cur != nil {
			lines = append(lines, line)
		}
	}
	flush()
	return facts
}

func matchFacts(facts []designFact, query string) []designFact {
	qNorm := norm(query)
	if qNorm == "" {
		return nil
	}
	qToks := tokens(qNorm)
	type hit struct {
		fact         designFact
		score, order int
	}
	var hits []hit
	for i, f := range facts {
		if sc := scoreFact(f, qNorm, qToks); sc > 0 {
			hits = append(hits, hit{f, sc, i})
		}
	}
	slices.SortFunc(hits, func(a, b hit) int {
		if c := cmp.Compare(b.score, a.score); c != 0 {
			return c
		}
		return cmp.Compare(a.order, b.order)
	})
	var out []designFact
	for _, h := range hits {
		if len(out) >= 2 || (hits[0].score >= 100 && h.score < 100) || h.score*2 < hits[0].score {
			break
		}
		out = append(out, h.fact)
	}
	return out
}

func scoreFact(f designFact, qNorm string, qToks []string) int {
	best, tokSet := 0, map[string]bool{}
	for _, raw := range append([]string{f.slug}, f.aliases...) {
		c := norm(raw)
		if c == "" {
			continue
		}
		if c == qNorm || singular(c) == singular(qNorm) {
			return 100
		}
		if len(qNorm) >= 3 && (strings.Contains(c, qNorm) || (len(c) >= 3 && strings.Contains(qNorm, c))) {
			best = max(best, 70)
		}
		for _, t := range tokens(c) {
			tokSet[t], tokSet[singular(t)] = true, true
		}
	}
	overlap := 0
	for _, qt := range qToks {
		if tokSet[qt] || tokSet[singular(qt)] {
			overlap++
		}
	}
	if overlap > 0 {
		sc := overlap * 25
		if overlap == len(qToks) {
			sc += 20
		}
		best = max(best, sc)
	}
	return best
}

func norm(s string) string {
	return strings.TrimSpace(nonAlnumRe.ReplaceAllString(strings.ToLower(s), " "))
}

func tokens(s string) []string {
	raw := strings.Fields(s)
	var out []string
	for _, w := range raw {
		if !slices.Contains(stopWords, w) {
			out = append(out, w)
		}
	}
	if len(out) == 0 {
		return raw
	}
	return out
}

func singular(w string) string {
	if len(w) > 3 && strings.HasSuffix(w, "s") && !strings.HasSuffix(w, "ss") {
		return w[:len(w)-1]
	}
	return w
}

func parsePeopleQuestions(content string) []peopleQuestion {
	var qs []peopleQuestion
	var cat, slug string
	var cur *peopleQuestion
	var lines []string
	flush := func() {
		if cur != nil {
			cur.body = strings.TrimSpace(strings.Join(lines, "\n"))
			qs, cur, lines = append(qs, *cur), nil, nil
		}
	}
	for _, line := range strings.Split(content, "\n") {
		t := strings.TrimSpace(line)
		if strings.HasPrefix(t, "## Category:") {
			flush()
			cat = strings.TrimSpace(strings.TrimPrefix(t, "## Category:"))
			slug = strings.ReplaceAll(norm(cat), " ", "-")
		} else if m := peopleQRe.FindStringSubmatch(t); m != nil {
			flush()
			if id, err := strconv.Atoi(m[1]); err == nil {
				cur = &peopleQuestion{id: id, category: cat, slug: slug, head: m[2]}
			}
		} else if strings.HasPrefix(t, "## ") {
			flush()
		} else if cur != nil {
			lines = append(lines, line)
		}
	}
	flush()
	return qs
}

func startNextReader(ctx context.Context, stdin io.Reader) <-chan struct{} {
	ch := make(chan struct{}, 4)
	if stdin == nil {
		return ch
	}
	go func() {
		sc := bufio.NewScanner(stdin)
		for sc.Scan() {
			if strings.EqualFold(strings.TrimSpace(sc.Text()), "next") {
				select {
				case ch <- struct{}{}:
				case <-ctx.Done():
					return
				}
			}
		}
	}()
	return ch
}

func waitPhase(ctx context.Context, nextCh <-chan struct{}, minutes int, tick time.Duration, stdout io.Writer) bool {
	if minutes <= 0 {
		return true
	}
	timer := time.NewTimer(time.Duration(minutes) * 60 * tick)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-nextCh:
		fmt.Fprintln(stdout, "Advancing early.")
		return true
	case <-timer.C:
		return true
	}
}
