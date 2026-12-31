package archive

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
)

type BranchSpec struct {
	Name string
	Sub  string
}

type InitOptions struct {
	Title       string
	ProbandFull string
	ProbandSex  string
	ProbandYear int
	ProbandPlace string
	Branches    []BranchSpec
}

// InitScaffold clears people/ and unclassified/ and creates a clean personal starter archive.
func InitScaffold(root string, opts InitOptions) (string, string, error) {
	peopleDir := filepath.Join(root, "people")
	unclDir := filepath.Join(root, "unclassified")
	_ = os.RemoveAll(peopleDir)
	_ = os.RemoveAll(unclDir)
	if err := os.MkdirAll(peopleDir, 0o755); err != nil {
		return "", "", err
	}
	if err := os.MkdirAll(unclDir, 0o755); err != nil {
		return "", "", err
	}
	if err := os.WriteFile(filepath.Join(unclDir, "index.yaml"), []byte("docs: []\n"), 0o644); err != nil {
		return "", "", err
	}

	parts := strings.Fields(strings.TrimSpace(opts.ProbandFull))
	surname := "Family"
	given := "Proband"
	patronymic := ""
	if len(parts) > 0 {
		surname = parts[0]
		given = surname
	}
	if len(parts) > 1 {
		given = parts[1]
	}
	if len(parts) > 2 {
		patronymic = strings.Join(parts[2:], " ")
	}

	surSlug := Slugify(surname, "family")
	givSlug := Slugify(given, "proband")
	probandID := fmt.Sprintf("%s-%s", surSlug, givSlug)
	if opts.ProbandYear > 0 {
		probandID = fmt.Sprintf("%s-%d", probandID, opts.ProbandYear)
	}

	branches := map[string]BranchConfig{}
	for idx, item := range opts.Branches {
		name := strings.TrimSpace(item.Name)
		if name == "" {
			continue
		}
		sub := strings.TrimSpace(item.Sub)
		if sub == "" {
			sub = "Родовая ветвь"
		}
		key := Slugify(strings.Fields(name)[0], fmt.Sprintf("branch%d", idx+1))
		if key == "proband" || branches[key].Name != "" {
			key = fmt.Sprintf("%s-%d", key, idx+1)
		}
		branches[key] = BranchConfig{
			Name:  name,
			Sub:   sub,
			Color: DefaultBranchPalette[idx%len(DefaultBranchPalette)],
		}
	}
	if len(branches) == 0 {
		sub := opts.ProbandPlace
		if sub == "" {
			sub = "Основная ветвь"
		}
		branches[surSlug] = BranchConfig{Name: surname, Sub: sub, Color: DefaultBranchPalette[0]}
	}

	title := strings.TrimSpace(opts.Title)
	if title == "" {
		title = "Древо семьи " + surname
	}
	curYear := time.Now().Year()
	sub := fmt.Sprintf("Семейный архив · %d", curYear)
	if opts.ProbandYear > 0 {
		sub = fmt.Sprintf("Семейный архив · %d–%d", opts.ProbandYear, curYear)
	}
	hide := true
	secFocus := "Фокус по роду"
	cfg := ArchiveConfig{
		ArchiveVersion:    "2.1",
		Title:             title,
		Subtitle:          sub,
		Bio:               fmt.Sprintf("Родословный архив семьи %s. Добавляйте карточки в people/ и запускайте drevo serve или drevo build.", surname),
		Proband:           probandID,
		SearchPlaceholder: surname + ", место, год, архив...",
		Privacy: PrivacyConfig{
			LivingCutoffYears:                DefaultLivingCutoffYears,
			PublicHideNonRedistributableScan: &hide,
		},
		Branches: branches,
		Groups: []GroupConfig{
			{Section: nil, ID: "all", Title: "Все персоны архива", Sub: "Полный архив: кровный род ({blood}) + свойственники и крёстные ({nonblood})"},
			{Section: &secFocus, ID: "direct", Title: "Только прямые предки", Sub: "{direct} прямых предков"},
			{Section: &secFocus, ID: "confirmed", Title: "Подтверждённые персоны", Sub: "Проверенные карточки"},
			{Section: &secFocus, ID: "candidates", Title: "Кандидаты и гипотезы", Sub: "Архивные зацепки на проверку"},
		},
		Letters: []LetterConfig{},
	}
	cfgBytes, err := yaml.Marshal(&cfg)
	if err != nil {
		return "", "", err
	}
	if err := os.WriteFile(filepath.Join(root, "archive.yaml"), cfgBytes, 0o644); err != nil {
		return "", "", err
	}

	sex := opts.ProbandSex
	if sex != "M" && sex != "F" && sex != "U" {
		sex = "U"
	}
	gen := 1
	var birth *EventInfo
	if opts.ProbandYear > 0 || opts.ProbandPlace != "" {
		birth = &EventInfo{Place: opts.ProbandPlace}
		if opts.ProbandYear > 0 {
			y := opts.ProbandYear
			birth.Year = &y
			birth.Date = fmt.Sprintf("%d", y)
		}
	}
	p := Person{
		ID: probandID,
		Name: PersonName{
			Full:       strings.TrimSpace(opts.ProbandFull),
			Short:      strings.TrimSpace(given + " " + surname),
			Surname:    surname,
			Given:      given,
			Patronymic: patronymic,
		},
		Sex:     sex,
		Living:  "living",
		Privacy: "restricted",
		Bloodline: BloodlineInfo{
			Scope:      "direct",
			Branch:     "proband",
			Generation: &gen,
			Relation:   "пробанд",
		},
		Status: "confirmed",
		Birth:  birth,
		Site:   &SiteHints{Groups: []string{"all", "direct", "confirmed"}},
	}
	pdir := filepath.Join(peopleDir, surSlug, probandID)
	if err := os.MkdirAll(pdir, 0o755); err != nil {
		return "", "", err
	}
	pBytes, err := yaml.Marshal(&p)
	if err != nil {
		return "", "", err
	}
	dataPath := filepath.Join(pdir, "data.yaml")
	if err := os.WriteFile(dataPath, pBytes, 0o644); err != nil {
		return "", "", err
	}
	return probandID, dataPath, nil
}
