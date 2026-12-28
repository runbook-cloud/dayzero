// Command certgen validates CNCF exam specs and generates docs/certifications.md.
package main

import (
	"bytes"
	"cmp"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"
)

var (
	canonicalExams = []string{"pca", "otca", "capa", "cgoa", "cnpa", "ica", "cca", "kca", "cba", "cnpe"}
	tagRe          = regexp.MustCompile(`^[a-z]+/[a-z0-9-]+/[a-z0-9-]+$`)
)

type ExamSpec struct {
	Exam           string `yaml:"exam"`
	Name           string `yaml:"name"`
	Format         string `yaml:"format"`
	CurriculumRepo string `yaml:"curriculum_repo"`
	CurriculumHead string `yaml:"curriculum_head"`
	PDFPath        string `yaml:"pdf_path"`
	PDFCommit      string `yaml:"pdf_commit"`
	PDFDate        string `yaml:"pdf_date"`
	DateRead       string `yaml:"date_read"`
	Domains        []struct {
		Name   string `yaml:"name"`
		Weight int    `yaml:"weight"`
		Topics []struct {
			Tag       string `yaml:"tag"`
			Title     string `yaml:"title"`
			Milestone string `yaml:"milestone"`
			KnownGap  string `yaml:"known_gap"`
		} `yaml:"topics"`
	} `yaml:"domains"`
}

type LabRef struct {
	Name   string   `yaml:"name"`
	Number int      `yaml:"number"`
	Status string   `yaml:"status"`
	Exams  []string `yaml:"exams"`
}

func main() { os.Exit(run(os.Args[1:], os.Stdout, os.Stderr)) }

func repoPath(rel string) string {
	if st, err := os.Stat("labs"); err == nil && st.IsDir() {
		return rel
	}
	return filepath.Join("..", rel)
}

func run(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("certgen", flag.ContinueOnError)
	fs.SetOutput(stderr)
	examsDir := fs.String("exams-dir", repoPath(filepath.Join("docs", "exams")), "exams YAML directory")
	labsDir := fs.String("labs-dir", repoPath("labs"), "labs directory")
	outPath := fs.String("out", repoPath(filepath.Join("docs", "certifications.md")), "output markdown file")
	check := fs.Bool("check", false, "verify output file matches generated content")
	if err := fs.Parse(args); err != nil || fs.NArg() > 0 {
		return 2
	}
	exams, validTags, err := loadExams(*examsDir)
	if err != nil {
		fmt.Fprintf(stderr, "validate exams: %v\n", err)
		return 1
	}
	tagToLabs, err := loadLabMappings(*labsDir, validTags)
	if err != nil {
		fmt.Fprintf(stderr, "validate labs: %v\n", err)
		return 1
	}
	rendered, err := renderMarkdown(exams, tagToLabs)
	if err != nil {
		fmt.Fprintf(stderr, "coverage check: %v\n", err)
		return 1
	}
	if *check {
		if existing, err := os.ReadFile(*outPath); err != nil || string(existing) != rendered {
			fmt.Fprintf(stderr, "%s is out of date; run 'make certs'\n", *outPath)
			return 1
		}
		fmt.Fprintf(stdout, "OK: %s is up to date (%d exams, %d topics)\n", *outPath, len(exams), len(validTags))
		return 0
	}
	if err := os.MkdirAll(filepath.Dir(*outPath), 0o755); err != nil || os.WriteFile(*outPath, []byte(rendered), 0o644) != nil {
		fmt.Fprintf(stderr, "write %s failed\n", *outPath)
		return 1
	}
	fmt.Fprintf(stdout, "Generated %s (%d exams, %d topics)\n", *outPath, len(exams), len(validTags))
	return 0
}

func loadExams(examsDir string) ([]ExamSpec, map[string]bool, error) {
	entries, err := os.ReadDir(examsDir)
	if err != nil {
		return nil, nil, err
	}
	for _, e := range entries {
		if !e.IsDir() && strings.HasSuffix(e.Name(), ".yaml") && !slices.Contains(canonicalExams, strings.TrimSuffix(e.Name(), ".yaml")) {
			return nil, nil, fmt.Errorf("unexpected exam file %q", e.Name())
		}
	}
	specs, validTags := make([]ExamSpec, 0, len(canonicalExams)), map[string]bool{}
	for _, slug := range canonicalExams {
		data, err := os.ReadFile(filepath.Join(examsDir, slug+".yaml"))
		if err != nil {
			return nil, nil, fmt.Errorf("missing exam spec %s.yaml: %w", slug, err)
		}
		var spec ExamSpec
		dec := yaml.NewDecoder(bytes.NewReader(data))
		dec.KnownFields(true)
		if err := dec.Decode(&spec); err != nil {
			return nil, nil, fmt.Errorf("%s.yaml: %w", slug, err)
		}
		if spec.Exam != slug || strings.TrimSpace(spec.Name) == "" || strings.TrimSpace(spec.Format) == "" ||
			strings.TrimSpace(spec.PDFPath) == "" || strings.TrimSpace(spec.PDFCommit) == "" ||
			strings.TrimSpace(spec.PDFDate) == "" || strings.TrimSpace(spec.DateRead) == "" || len(spec.Domains) == 0 {
			return nil, nil, fmt.Errorf("%s.yaml: missing or invalid metadata", slug)
		}
		sum := 0
		for _, dom := range spec.Domains {
			if strings.TrimSpace(dom.Name) == "" || dom.Weight <= 0 {
				return nil, nil, fmt.Errorf("%s.yaml: invalid domain %q", slug, dom.Name)
			}
			sum += dom.Weight
			for _, t := range dom.Topics {
				if !tagRe.MatchString(t.Tag) || !strings.HasPrefix(t.Tag, slug+"/") || strings.TrimSpace(t.Title) == "" {
					return nil, nil, fmt.Errorf("%s.yaml: invalid topic %q", slug, t.Tag)
				}
				if validTags[t.Tag] {
					return nil, nil, fmt.Errorf("duplicate topic tag %q", t.Tag)
				}
				validTags[t.Tag] = true
			}
		}
		if sum != 100 {
			return nil, nil, fmt.Errorf("%s.yaml: domain weights sum to %d (want 100)", slug, sum)
		}
		specs = append(specs, spec)
	}
	return specs, validTags, nil
}

func loadLabMappings(labsDir string, validTags map[string]bool) (map[string][]LabRef, error) {
	entries, err := os.ReadDir(labsDir)
	if err != nil {
		return nil, err
	}
	var labs []LabRef
	for _, e := range entries {
		if !e.IsDir() || strings.HasPrefix(e.Name(), ".") || strings.HasPrefix(e.Name(), "_") {
			continue
		}
		data, err := os.ReadFile(filepath.Join(labsDir, e.Name(), "lab.yaml"))
		if err != nil {
			return nil, fmt.Errorf("%s: %w", e.Name(), err)
		}
		var lab LabRef
		if err := yaml.Unmarshal(data, &lab); err != nil {
			return nil, fmt.Errorf("%s: %w", e.Name(), err)
		}
		lab.Name = cmp.Or(lab.Name, e.Name())
		labs = append(labs, lab)
	}
	slices.SortFunc(labs, func(a, b LabRef) int { return cmp.Or(cmp.Compare(a.Number, b.Number), cmp.Compare(a.Name, b.Name)) })
	tagToLabs := map[string][]LabRef{}
	for _, lab := range labs {
		seen := map[string]bool{}
		for _, tag := range lab.Exams {
			if !validTags[tag] {
				return nil, fmt.Errorf("lab %q references unknown exam tag %q", lab.Name, tag)
			}
			if !seen[tag] {
				seen[tag] = true
				tagToLabs[tag] = append(tagToLabs[tag], lab)
			}
		}
	}
	return tagToLabs, nil
}

const headerDoc = `<!-- DO NOT HAND-EDIT. Generated by ` + "`make certs`" + ` from docs/exams/*.yaml and labs/*/lab.yaml. -->

# CNCF Certification Coverage Matrix

> **Disclaimer:** Passing ` + "`dayzero`" + ` labs is not a prediction or guarantee of an exam result. Labs are original engineering exercises built around Ledger (` + "`phoenix-*`" + ` and ` + "`wren-*`" + `) mapped to publicly published CNCF curricula. No real exam questions are used.

Generated from ` + "`docs/exams/*.yaml`" + ` and ` + "`labs/*/lab.yaml`" + `. Run ` + "`make certs`" + ` to regenerate and ` + "`make certs-check`" + ` to verify no drift.

## Summary

| Exam | Name | Format | Domains | Topics | Weight | Ready Topics | Official PDF | PDF Commit | PDF Date | Date Read |
|---|---|---|---:|---:|---:|---:|---|---|---|---|
`

func renderMarkdown(exams []ExamSpec, tagToLabs map[string][]LabRef) (string, error) {
	var summary, details strings.Builder
	summary.WriteString(headerDoc)
	var uncovered []string
	totDom, totTop, totReady := 0, 0, 0
	for _, ex := range exams {
		tc, rc := 0, 0
		var rows strings.Builder
		for _, dom := range ex.Domains {
			for _, t := range dom.Topics {
				tc++
				labs := tagToLabs[t.Tag]
				if len(labs) == 0 && strings.TrimSpace(t.KnownGap) == "" {
					uncovered = append(uncovered, t.Tag)
				}
				if slices.ContainsFunc(labs, func(l LabRef) bool { return l.Status == "ready" }) {
					rc++
				}
				notes := strings.TrimSpace(t.Milestone)
				if gap := strings.TrimSpace(t.KnownGap); gap != "" {
					notes = strings.TrimSpace(notes + " Known gap: " + gap)
				}
				fmt.Fprintf(&rows, "| %s | %d%% | %s | `%s` | %s | %s |\n",
					esc(dom.Name), dom.Weight, esc(t.Title), esc(t.Tag), formatLabs(labs), esc(notes))
			}
		}
		totDom, totTop, totReady = totDom+len(ex.Domains), totTop+tc, totReady+rc
		sha := ex.PDFCommit
		if len(sha) > 12 {
			sha = sha[:12]
		}
		fmt.Fprintf(&summary, "| %s | %s | %s | %d | %d | 100%% | %d | `%s` | `%s` | %s | %s |\n",
			strings.ToUpper(ex.Exam), esc(ex.Name), esc(ex.Format), len(ex.Domains), tc, rc,
			esc(ex.PDFPath), esc(sha), esc(ex.PDFDate), esc(ex.DateRead))
		fmt.Fprintf(&details, "\n## %s - %s\n\n- Format: %s\n", strings.ToUpper(ex.Exam), ex.Name, ex.Format)
		if ex.CurriculumRepo != "" {
			fmt.Fprintf(&details, "- Curriculum repository: %s (HEAD `%s`)\n", ex.CurriculumRepo, ex.CurriculumHead)
		}
		fmt.Fprintf(&details, "- Official PDF: `%s` (commit `%s`, dated `%s`, read `%s`)\n- Domains: %d | Competencies: %d | Weight total: 100%%\n\n| Domain | Weight | Topic | Tag | Lab(s) | Milestone / Notes |\n|---|---:|---|---|---|---|\n%s",
			ex.PDFPath, ex.PDFCommit, ex.PDFDate, ex.DateRead, len(ex.Domains), tc, rows.String())
	}
	if len(uncovered) > 0 {
		return "", fmt.Errorf("uncovered topics without known_gap: %s", strings.Join(uncovered, ", "))
	}
	fmt.Fprintf(&summary, "| **Total** | **%d Exams** | - | **%d** | **%d** | **100%% each** | **%d** | - | - | - | - |\n",
		len(exams), totDom, totTop, totReady)
	return summary.String() + details.String(), nil
}

func formatLabs(labs []LabRef) string {
	if len(labs) == 0 {
		return "Known gap"
	}
	parts := make([]string, len(labs))
	for i, l := range labs {
		parts[i] = fmt.Sprintf("%d `%s` (%s)", l.Number, l.Name, cmp.Or(l.Status, "planned"))
	}
	return strings.Join(parts, ", ")
}

func esc(s string) string {
	return strings.ReplaceAll(strings.ReplaceAll(s, "\n", " "), "|", `\|`)
}
