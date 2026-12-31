package archive

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func repoRoot(t *testing.T) string {
	t.Helper()
	wd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	return filepath.Clean(filepath.Join(wd, "..", ".."))
}

func TestArchiveValidatesCleanly(t *testing.T) {
	a, err := Load(repoRoot(t))
	if err != nil {
		t.Fatalf("Load failed: %v", err)
	}
	vr := Validate(a, true, 0)
	if len(vr.Errors) > 0 {
		t.Fatalf("unexpected validation errors: %v", vr.Errors)
	}
	if len(vr.Warnings) > 0 {
		t.Fatalf("unexpected validation warnings: %v", vr.Warnings)
	}
	if a.Config.Proband == "sokolov-alexey-1996" && len(a.People) < 50 {
		t.Fatalf("expected rich demo archive, got %d people", len(a.People))
	}
	if len(a.People) < 1 {
		t.Fatalf("expected at least 1 person in archive")
	}
}

func TestPublicBuildMasksLivingAndNonRedistributableScans(t *testing.T) {
	a, err := Load(repoRoot(t))
	if err != nil {
		t.Fatalf("Load failed: %v", err)
	}
	local := BuildSiteData(a, SiteOptions{PublicOnly: false})
	pub := BuildSiteData(a, SiteOptions{PublicOnly: true})

	if a.Config.Proband == "sokolov-alexey-1996" {
		if local.Counts.Records != 3 {
			t.Fatalf("expected 3 local records, got %d", local.Counts.Records)
		}
		if pub.Counts.Records != 1 {
			t.Fatalf("expected 1 public redistributable record, got %d", pub.Counts.Records)
		}
		if pub.Records[0].ID != "D-0001" {
			t.Fatalf("expected D-0001 in public records, got %s", pub.Records[0].ID)
		}

		var ivan, alex *SitePerson
		for i := range pub.Persons {
			switch pub.Persons[i].ID {
			case "sokolov-ivan-1914":
				ivan = &pub.Persons[i]
			case "sokolov-alexey-1996":
				alex = &pub.Persons[i]
			}
		}
		if ivan == nil || len(ivan.Artifacts) != 1 {
			t.Fatalf("expected sokolov-ivan-1914 with 1 artifact")
		}
		if ivan.Artifacts[0].Img != nil || !ivan.Artifacts[0].ScanHidden {
			t.Fatalf("expected non-redistributable archive scan to be hidden in public mode")
		}
		if !strings.HasPrefix(ivan.Artifacts[0].URL, "https://") {
			t.Fatalf("expected external archive URL preserved, got %q", ivan.Artifacts[0].URL)
		}
		if alex == nil || alex.Birth != nil || alex.Place != "" {
			t.Fatalf("expected living proband details masked in public mode")
		}
		return
	}

	// Generic check after `drevo init`: verify living proband is masked in --public
	proband := a.People[a.Config.Proband]
	if proband != nil && IsPresumedLiving(proband, 0, a.Config.Privacy.CutoffYears()) {
		var pubProb *SitePerson
		for i := range pub.Persons {
			if pub.Persons[i].ID == a.Config.Proband {
				pubProb = &pub.Persons[i]
				break
			}
		}
		if pubProb == nil || pubProb.Birth != nil || pubProb.Place != "" || pubProb.Notes != "" {
			t.Fatalf("expected living proband %s details masked in public mode", a.Config.Proband)
		}
	}
}

func TestGedcomExportAndRoundtripImport(t *testing.T) {
	root := repoRoot(t)
	a, err := Load(root)
	if err != nil {
		t.Fatalf("Load failed: %v", err)
	}

	fullGed, nIndi, nFam := ExportGEDCOM(a, false, false)
	if a.Config.Proband == "sokolov-alexey-1996" && (nIndi < 50 || nFam < 10) {
		t.Fatalf("unexpected GEDCOM size: INDI=%d FAM=%d", nIndi, nFam)
	}
	if nIndi < 1 {
		t.Fatalf("expected at least 1 INDI in GEDCOM, got %d", nIndi)
	}

	pubGed, _, _ := ExportGEDCOM(a, true, false)
	proband := a.People[a.Config.Proband]
	if proband != nil && IsPresumedLiving(proband, 0, a.Config.Privacy.CutoffYears()) {
		if !strings.Contains(pubGed, "1 RESN privacy") {
			t.Fatalf("public GEDCOM missing RESN privacy")
		}
	}
	if a.Config.Proband == "sokolov-alexey-1996" && !strings.Contains(pubGed, "@#DJULIAN@ 3 FEB 1914") {
		t.Fatalf("GEDCOM missing Julian date formatting")
	}

	tmp := t.TempDir()
	gedPath := filepath.Join(tmp, "full.ged")
	if err := os.WriteFile(gedPath, []byte(fullGed), 0o644); err != nil {
		t.Fatal(err)
	}

	work := filepath.Join(tmp, "repo")
	if err := os.MkdirAll(work, 0o755); err != nil {
		t.Fatal(err)
	}
	schemaBytes, err := os.ReadFile(filepath.Join(root, "schema.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(work, "schema.yaml"), schemaBytes, 0o644); err != nil {
		t.Fatal(err)
	}

	probandHint := ""
	if proband != nil {
		probandHint = proband.Name.Full
	}
	res, err := ImportGEDCOM(gedPath, work, true, probandHint, "")
	if err != nil {
		t.Fatalf("ImportGEDCOM failed: %v", err)
	}
	if res.Written != nIndi {
		t.Fatalf("expected %d imported persons, got %d", nIndi, res.Written)
	}
	if a.Config.Proband == "sokolov-alexey-1996" && res.ProbandSlug != "sokolov-alexey-1996" {
		t.Fatalf("expected proband sokolov-alexey-1996, got %s", res.ProbandSlug)
	}

	impArch, err := Load(work)
	if err != nil {
		t.Fatalf("Load imported archive failed: %v", err)
	}
	vr := Validate(impArch, true, 0)
	if !vr.OK() {
		t.Fatalf("imported archive validation errors: %v", vr.Errors)
	}
}

func TestInitScaffoldCreatesValidArchive(t *testing.T) {
	root := repoRoot(t)
	tmp := t.TempDir()
	schemaBytes, err := os.ReadFile(filepath.Join(root, "schema.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(tmp, "schema.yaml"), schemaBytes, 0o644); err != nil {
		t.Fatal(err)
	}

	pid, dataPath, err := InitScaffold(tmp, InitOptions{
		Title:        "Древо семьи Петровых",
		ProbandFull:  "Петров Иван Сергеевич",
		ProbandSex:   "M",
		ProbandYear:  1992,
		ProbandPlace: "г. Казань",
		Branches:     []BranchSpec{{Name: "Петровы", Sub: "Татарстан"}, {Name: "Смирновы", Sub: "Киров"}},
	})
	if err != nil {
		t.Fatalf("InitScaffold failed: %v", err)
	}
	if pid != "petrov-ivan-1992" {
		t.Fatalf("unexpected proband ID: %s", pid)
	}
	if _, err := os.Stat(dataPath); err != nil {
		t.Fatalf("expected starter card at %s", dataPath)
	}

	a, err := Load(tmp)
	if err != nil {
		t.Fatalf("Load after init failed: %v", err)
	}
	vr := Validate(a, true, 0)
	if !vr.OK() || len(vr.Warnings) > 0 {
		t.Fatalf("expected clean validation after init, errors=%v warnings=%v", vr.Errors, vr.Warnings)
	}
}
