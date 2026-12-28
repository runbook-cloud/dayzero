package main

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func setupValidFixture(t *testing.T) (examsDir, labsDir, outPath string) {
	t.Helper()
	root := t.TempDir()
	examsDir = filepath.Join(root, "exams")
	labsDir = filepath.Join(root, "labs")
	outPath = filepath.Join(root, "docs", "certifications.md")
	if err := os.MkdirAll(examsDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(labsDir, 0o755); err != nil {
		t.Fatal(err)
	}
	var allTags []string
	for i, slug := range canonicalExams {
		tag1 := fmt.Sprintf("%s/core/topic-one", slug)
		tag2 := fmt.Sprintf("%s/ops/topic-two", slug)
		allTags = append(allTags, tag1)
		gapLine := ""
		if slug == "cnpe" {
			gapLine = `known_gap: "Covered conceptually in notes"`
		} else {
			allTags = append(allTags, tag2)
		}
		yamlDoc := fmt.Sprintf(`exam: %s
name: "Exam %s | Official"
format: "Multiple-choice"
curriculum_repo: "https://github.com/cncf/curriculum"
curriculum_head: "1e0dae46548505a7e7cb6f3b692bd04bf2c12381"
pdf_path: "%s_Curriculum.pdf"
pdf_commit: "abcdef0123456789abcdef0123456789abcdef0%d"
pdf_date: "2026-01-01"
date_read: "2026-12-28"
domains:
  - name: "Core"
    weight: 60
    topics:
      - tag: "%s"
        title: "Topic One"
        milestone: "Lab 1 M1: build | test"
        known_gap: ""
  - name: "Ops"
    weight: 40
    topics:
      - tag: "%s"
        title: "Topic Two"
        milestone: "Lab 2 M1"
        %s
`, slug, strings.ToUpper(slug), strings.ToUpper(slug), i, tag1, tag2, gapLine)
		if err := os.WriteFile(filepath.Join(examsDir, slug+".yaml"), []byte(yamlDoc), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	writeLab := func(name string, num int, status string, tags []string) {
		dir := filepath.Join(labsDir, name)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		var b strings.Builder
		fmt.Fprintf(&b, "name: %s\nnumber: %d\nstatus: %s\nexams:\n", name, num, status)
		for _, tg := range tags {
			fmt.Fprintf(&b, "  - %s\n", tg)
		}
		if err := os.WriteFile(filepath.Join(dir, "lab.yaml"), []byte(b.String()), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	// Lab 1 covers first tag (duplicated intentionally to verify dedup); Lab 2 covers rest.
	writeLab("lab-one", 1, "ready", []string{allTags[0], allTags[0]})
	writeLab("lab-two", 2, "planned", allTags)
	if err := os.MkdirAll(filepath.Join(labsDir, "_ignored"), 0o755); err != nil {
		t.Fatal(err)
	}
	return examsDir, labsDir, outPath
}

func TestCertgenGenerateAndCheck(t *testing.T) {
	examsDir, labsDir, outPath := setupValidFixture(t)

	var out, errBuf bytes.Buffer
	if code := run([]string{"-exams-dir", examsDir, "-labs-dir", labsDir, "-out", outPath}, &out, &errBuf); code != 0 {
		t.Fatalf("generate code=%d stderr=%s", code, errBuf.String())
	}
	if !strings.Contains(out.String(), "10 exams, 20 topics") {
		t.Errorf("unexpected stdout: %s", out.String())
	}
	contentBytes, err := os.ReadFile(outPath)
	if err != nil {
		t.Fatal(err)
	}
	content := string(contentBytes)
	for _, want := range []string{
		"DO NOT HAND-EDIT",
		"not a prediction",
		"Exam PCA \\| Official",
		"1 `lab-one` (ready), 2 `lab-two` (planned)",
		"Known gap: Covered conceptually in notes",
		"| **Total** | **10 Exams** |",
		"## PCA - Exam PCA | Official",
		"## CNPE - Exam CNPE | Official",
	} {
		if !strings.Contains(content, want) {
			t.Errorf("generated markdown missing %q", want)
		}
	}
	// Verify canonical ordering: PCA before OTCA before CNPE.
	if strings.Index(content, "## PCA -") >= strings.Index(content, "## OTCA -") ||
		strings.Index(content, "## OTCA -") >= strings.Index(content, "## CNPE -") {
		t.Errorf("exams not rendered in canonical order")
	}

	// -check passes on fresh file.
	out.Reset()
	errBuf.Reset()
	if code := run([]string{"-exams-dir", examsDir, "-labs-dir", labsDir, "-out", outPath, "-check"}, &out, &errBuf); code != 0 {
		t.Fatalf("check code=%d stderr=%s", code, errBuf.String())
	}

	// -check detects drift.
	if err := os.WriteFile(outPath, []byte(content+"\ndrift\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	errBuf.Reset()
	if code := run([]string{"-exams-dir", examsDir, "-labs-dir", labsDir, "-out", outPath, "-check"}, &out, &errBuf); code != 1 {
		t.Errorf("drift check code=%d, want 1", code)
	}

	// -check fails when output file missing.
	_ = os.Remove(outPath)
	if code := run([]string{"-exams-dir", examsDir, "-labs-dir", labsDir, "-out", outPath, "-check"}, &out, &errBuf); code != 1 {
		t.Errorf("missing out check code=%d, want 1", code)
	}
}

func TestCertgenValidationErrors(t *testing.T) {
	t.Run("bad-flags", func(t *testing.T) {
		var out, errBuf bytes.Buffer
		if code := run([]string{"-unknown-flag"}, &out, &errBuf); code != 2 {
			t.Errorf("code=%d, want 2", code)
		}
		if code := run([]string{"extra"}, &out, &errBuf); code != 2 {
			t.Errorf("code=%d, want 2", code)
		}
	})

	t.Run("unexpected-exam-file", func(t *testing.T) {
		examsDir, labsDir, outPath := setupValidFixture(t)
		_ = os.WriteFile(filepath.Join(examsDir, "extra.yaml"), []byte("exam: extra\n"), 0o644)
		var out, errBuf bytes.Buffer
		if code := run([]string{"-exams-dir", examsDir, "-labs-dir", labsDir, "-out", outPath}, &out, &errBuf); code != 1 {
			t.Errorf("code=%d, want 1", code)
		}
	})

	t.Run("missing-exam-file", func(t *testing.T) {
		examsDir, labsDir, outPath := setupValidFixture(t)
		_ = os.Remove(filepath.Join(examsDir, "cba.yaml"))
		var out, errBuf bytes.Buffer
		if code := run([]string{"-exams-dir", examsDir, "-labs-dir", labsDir, "-out", outPath}, &out, &errBuf); code != 1 {
			t.Errorf("code=%d, want 1", code)
		}
	})

	t.Run("weight-not-100", func(t *testing.T) {
		examsDir, labsDir, outPath := setupValidFixture(t)
		p := filepath.Join(examsDir, "pca.yaml")
		raw, _ := os.ReadFile(p)
		_ = os.WriteFile(p, []byte(strings.Replace(string(raw), "weight: 60", "weight: 55", 1)), 0o644)
		var out, errBuf bytes.Buffer
		if code := run([]string{"-exams-dir", examsDir, "-labs-dir", labsDir, "-out", outPath}, &out, &errBuf); code != 1 || !strings.Contains(errBuf.String(), "95") {
			t.Errorf("code=%d stderr=%s", code, errBuf.String())
		}
	})

	t.Run("duplicate-tag", func(t *testing.T) {
		examsDir, labsDir, outPath := setupValidFixture(t)
		p := filepath.Join(examsDir, "pca.yaml")
		raw, _ := os.ReadFile(p)
		_ = os.WriteFile(p, []byte(strings.Replace(string(raw), "pca/ops/topic-two", "pca/core/topic-one", 1)), 0o644)
		var out, errBuf bytes.Buffer
		if code := run([]string{"-exams-dir", examsDir, "-labs-dir", labsDir, "-out", outPath}, &out, &errBuf); code != 1 {
			t.Errorf("code=%d, want 1", code)
		}
	})

	t.Run("invalid-tag-prefix", func(t *testing.T) {
		examsDir, labsDir, outPath := setupValidFixture(t)
		p := filepath.Join(examsDir, "pca.yaml")
		raw, _ := os.ReadFile(p)
		_ = os.WriteFile(p, []byte(strings.Replace(string(raw), "pca/core/topic-one", "bad/core/topic-one", 1)), 0o644)
		var out, errBuf bytes.Buffer
		if code := run([]string{"-exams-dir", examsDir, "-labs-dir", labsDir, "-out", outPath}, &out, &errBuf); code != 1 {
			t.Errorf("code=%d, want 1", code)
		}
	})

	t.Run("unknown-lab-tag", func(t *testing.T) {
		examsDir, labsDir, outPath := setupValidFixture(t)
		p := filepath.Join(labsDir, "lab-one", "lab.yaml")
		raw, _ := os.ReadFile(p)
		_ = os.WriteFile(p, []byte(string(raw)+"  - pca/nope/unknown\n"), 0o644)
		var out, errBuf bytes.Buffer
		if code := run([]string{"-exams-dir", examsDir, "-labs-dir", labsDir, "-out", outPath}, &out, &errBuf); code != 1 || !strings.Contains(errBuf.String(), "unknown exam tag") {
			t.Errorf("code=%d stderr=%s", code, errBuf.String())
		}
	})

	t.Run("uncovered-topic", func(t *testing.T) {
		examsDir, labsDir, outPath := setupValidFixture(t)
		p := filepath.Join(labsDir, "lab-two", "lab.yaml")
		raw, _ := os.ReadFile(p)
		_ = os.WriteFile(p, []byte(strings.Replace(string(raw), "  - pca/ops/topic-two\n", "", 1)), 0o644)
		var out, errBuf bytes.Buffer
		if code := run([]string{"-exams-dir", examsDir, "-labs-dir", labsDir, "-out", outPath}, &out, &errBuf); code != 1 || !strings.Contains(errBuf.String(), "pca/ops/topic-two") {
			t.Errorf("code=%d stderr=%s", code, errBuf.String())
		}
	})
}
