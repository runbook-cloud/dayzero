// Command list prints the lab catalog or queries one field from lab.yaml.
package main

import (
	"bytes"
	"cmp"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"text/tabwriter"
	"time"

	"go.yaml.in/yaml/v3"
)

type Lab struct {
	Name, Title, Track, Level, Hours, Status, Language string
	Number                                             int
	Needs                                              struct {
		Docker, Kind, VCluster, Lima, KWOK bool
		RAMGB                              float64  `yaml:"ram_gb"`
		Tools                              []string `yaml:"tools"`
	} `yaml:"needs"`
	TestTimeout            string `yaml:"test_timeout"`
	VerifyCleanReprovision bool   `yaml:"verify_clean_reprovision"`
	CI                     struct {
		Verify     bool   `yaml:"verify"`
		VMValidate bool   `yaml:"vm_validate"`
		SkipReason string `yaml:"skip_reason"`
	} `yaml:"ci"`
	Exams []string `yaml:"exams"`
}

var (
	tracks   = []string{"core", "extended", "certification"}
	levels   = []string{"foundational", "intermediate", "advanced"}
	statuses = []string{"ready", "planned"}
)

func main() { os.Exit(run(os.Args[1:], os.Stdout, os.Stderr)) }

func defaultLabsDir() string {
	if st, err := os.Stat("labs"); err == nil && st.IsDir() {
		return "labs"
	}
	return filepath.Join("..", "labs")
}

func run(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("list", flag.ContinueOnError)
	fs.SetOutput(stderr)
	labsDir := fs.String("labs-dir", defaultLabsDir(), "labs directory")
	track, level := fs.String("track", "", "track"), fs.String("level", "", "level")
	exam, status := fs.String("exam", "", "exam"), fs.String("status", "", "status")
	query, field := fs.String("query", "", "lab slug"), fs.String("field", "", "field name")
	if err := fs.Parse(args); err != nil || fs.NArg() > 0 || (*query != "") != (*field != "") {
		fmt.Fprintln(stderr, "invalid flags: use optional filters or both -query and -field")
		return 2
	}
	if *query != "" {
		lab, err := loadLab(filepath.Join(*labsDir, *query), *query)
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				fmt.Fprintf(stderr, "unknown lab %q\n", *query)
				return 2
			}
			fmt.Fprintf(stderr, "load lab %q: %v\n", *query, err)
			return 1
		}
		val, ok := queryField(lab, *field)
		if !ok {
			fmt.Fprintf(stderr, "unknown field %q\n", *field)
			return 2
		}
		fmt.Fprintln(stdout, val)
		return 0
	}
	if (*track != "" && !slices.Contains(tracks, *track)) ||
		(*level != "" && !slices.Contains(levels, *level)) ||
		(*status != "" && !slices.Contains(statuses, *status)) {
		fmt.Fprintln(stderr, "invalid filter value")
		return 2
	}
	labs, err := loadLabs(*labsDir)
	if err != nil {
		fmt.Fprintf(stderr, "load labs: %v\n", err)
		return 1
	}
	writeTable(stdout, filterLabs(labs, *track, *level, strings.ToLower(*exam), *status))
	return 0
}

func loadLabs(labsDir string) ([]Lab, error) {
	entries, err := os.ReadDir(labsDir)
	if err != nil {
		return nil, err
	}
	var labs []Lab
	seen := map[int]string{}
	for _, e := range entries {
		if !e.IsDir() || strings.HasPrefix(e.Name(), ".") || strings.HasPrefix(e.Name(), "_") {
			continue
		}
		lab, err := loadLab(filepath.Join(labsDir, e.Name()), e.Name())
		if err != nil {
			return nil, fmt.Errorf("%s: %w", e.Name(), err)
		}
		if prev, dup := seen[lab.Number]; dup {
			return nil, fmt.Errorf("duplicate lab number %d (%s and %s)", lab.Number, prev, lab.Name)
		}
		seen[lab.Number] = lab.Name
		labs = append(labs, lab)
	}
	slices.SortFunc(labs, func(a, b Lab) int { return cmp.Or(cmp.Compare(a.Number, b.Number), cmp.Compare(a.Name, b.Name)) })
	return labs, nil
}

func loadLab(dir, dirName string) (Lab, error) {
	data, err := os.ReadFile(filepath.Join(dir, "lab.yaml"))
	if err != nil {
		return Lab{}, err
	}
	var lab Lab
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)
	if err := dec.Decode(&lab); err != nil {
		return Lab{}, err
	}
	if lab.Name != dirName || lab.Number <= 0 || strings.TrimSpace(lab.Title) == "" || strings.TrimSpace(lab.Hours) == "" ||
		!slices.Contains(tracks, lab.Track) || !slices.Contains(levels, lab.Level) || !slices.Contains(statuses, lab.Status) {
		return Lab{}, fmt.Errorf("invalid required metadata in lab.yaml")
	}
	if lab.TestTimeout != "" {
		if d, err := time.ParseDuration(lab.TestTimeout); err != nil || d <= 0 {
			return Lab{}, fmt.Errorf("invalid test_timeout %q", lab.TestTimeout)
		}
	}
	return lab, nil
}

func filterLabs(labs []Lab, track, level, exam, status string) []Lab {
	var out []Lab
	for _, l := range labs {
		if (track != "" && l.Track != track) || (level != "" && l.Level != level) || (status != "" && l.Status != status) {
			continue
		}
		if exam != "" && !slices.ContainsFunc(l.Exams, func(t string) bool {
			lt := strings.ToLower(t)
			return lt == exam || strings.HasPrefix(lt, exam+"/")
		}) {
			continue
		}
		out = append(out, l)
	}
	return out
}

func queryField(l Lab, field string) (string, bool) {
	val, ok := map[string]string{
		"name": l.Name, "number": strconv.Itoa(l.Number), "title": l.Title, "track": l.Track,
		"level": l.Level, "hours": l.Hours, "status": l.Status, "language": l.Language,
		"test_timeout": cmp.Or(l.TestTimeout, "5m"), "verify_clean_reprovision": strconv.FormatBool(l.VerifyCleanReprovision),
		"needs.docker": strconv.FormatBool(l.Needs.Docker), "needs.kind": strconv.FormatBool(l.Needs.Kind),
		"needs.vcluster": strconv.FormatBool(l.Needs.VCluster), "needs.lima": strconv.FormatBool(l.Needs.Lima),
		"needs.kwok": strconv.FormatBool(l.Needs.KWOK), "needs.ram_gb": strconv.FormatFloat(l.Needs.RAMGB, 'f', -1, 64),
		"needs.tools": strings.Join(l.Needs.Tools, " "), "ci.verify": strconv.FormatBool(l.CI.Verify),
		"ci.vm_validate": strconv.FormatBool(l.CI.VMValidate), "ci.skip_reason": l.CI.SkipReason,
	}[field]
	return val, ok
}

func writeTable(w io.Writer, labs []Lab) {
	tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
	fmt.Fprintln(tw, "NUM\tLAB\tTRACK\tLEVEL\tHOURS\tNEEDS\tRAM\tSTATUS")
	ready := 0
	for _, l := range labs {
		if l.Status == "ready" {
			ready++
		}
		ram := "<1G"
		if l.Needs.RAMGB > 0 {
			ram = strconv.FormatFloat(l.Needs.RAMGB, 'f', -1, 64) + "G"
		}
		var needs []string
		for _, pair := range []struct {
			on bool
			n  string
		}{{l.Needs.Kind, "kind"}, {l.Needs.VCluster, "vcluster"}, {l.Needs.Lima, "lima"}, {l.Needs.KWOK, "kwok"}} {
			if pair.on {
				needs = append(needs, pair.n)
			}
		}
		needStr := cmp.Or(strings.Join(needs, ","), map[bool]string{true: "docker", false: "none"}[l.Needs.Docker])
		fmt.Fprintf(tw, "%d\t%s\t%s\t%s\t%s\t%s\t%s\t%s\n", l.Number, l.Name, l.Track, l.Level, l.Hours, needStr, ram, l.Status)
	}
	_ = tw.Flush()
	fmt.Fprintf(w, "\nReady: %d / %d | Planned: %d / %d\n", ready, len(labs), len(labs)-ready, len(labs))
}
