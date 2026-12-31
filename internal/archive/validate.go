package archive

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"time"
)

type ValidationResult struct {
	Errors   []string
	Warnings []string
}

func (r ValidationResult) OK() bool {
	return len(r.Errors) == 0
}

// IsPresumedLiving enforces the strict 110-year living privacy cutoff.
func IsPresumedLiving(p *Person, currentYear, cutoffYears int) bool {
	if currentYear == 0 {
		currentYear = time.Now().Year()
	}
	if cutoffYears <= 0 {
		cutoffYears = DefaultLivingCutoffYears
	}
	if p.Living == "living" {
		return true
	}
	if p.Living == "deceased" {
		return false
	}
	if p.Death != nil && (p.Death.Year != nil || strings.TrimSpace(p.Death.Date) != "") {
		return false
	}
	if p.Birth == nil || p.Birth.Year == nil {
		return p.Bloodline.Generation != nil && *p.Bloodline.Generation <= 4
	}
	return *p.Birth.Year >= (currentYear - cutoffYears)
}

func SHA256File(path string) (string, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:]), nil
}

// Validate checks schema conformance, dynamic branches, links, SHA-256, biological bounds, calendar hygiene and living privacy.
func Validate(a *Archive, checkSHA bool, currentYear int) ValidationResult {
	var res ValidationResult
	if currentYear == 0 {
		currentYear = time.Now().Year()
	}
	cutoff := a.Config.Privacy.CutoffYears()

	pattern := a.Schema.Conventions.PersonFolderPattern
	if pattern == "" {
		pattern = "^[a-z0-9]+(-[a-z0-9]+)*$"
	}
	slugRe := regexp.MustCompile(pattern)

	allowedBranches := map[string]bool{"proband": true}
	for k := range a.Config.Branches {
		allowedBranches[k] = true
	}
	if len(a.Config.Branches) == 0 {
		res.Warnings = append(res.Warnings, "archive.yaml: no branches defined under 'branches'")
	}

	if len(a.People) == 0 {
		res.Errors = append(res.Errors, "No person folders (people/*/*/data.yaml) found!")
		return res
	}

	if a.Config.Proband != "" {
		if _, ok := a.People[a.Config.Proband]; !ok {
			res.Errors = append(res.Errors, fmt.Sprintf("archive.yaml: proband '%s' not found in people/", a.Config.Proband))
		}
	}

	type docRegEntry struct {
		target string
		src    string
	}
	docRegistry := map[string]docRegEntry{}
	type claimRegEntry struct {
		ctype   string
		sources string
		src     string
	}
	claimRegistry := map[string]claimRegEntry{}

	canonicalTarget := func(baseDir, file, ref, urlStr, title string, omitted map[string]any) string {
		if file != "" {
			rel, _ := filepath.Rel(a.Root, filepath.Clean(filepath.Join(baseDir, file)))
			return "file:" + filepath.ToSlash(rel)
		}
		if ref != "" {
			rel, _ := filepath.Rel(a.Root, filepath.Clean(filepath.Join(baseDir, ref)))
			return "file:" + filepath.ToSlash(rel)
		}
		if omitted != nil {
			if f, ok := omitted["file"].(string); ok && f != "" {
				return "omitted:" + filepath.ToSlash(f)
			}
		}
		if urlStr != "" {
			if strings.HasPrefix(urlStr, "http://") || strings.HasPrefix(urlStr, "https://") {
				return "url:" + urlStr
			}
			rel, _ := filepath.Rel(a.Root, filepath.Clean(filepath.Join(baseDir, urlStr)))
			return "url:" + filepath.ToSlash(rel)
		}
		return "none:" + strings.TrimSpace(title)
	}

	registerDocID := func(did, target, src string) {
		if did == "" {
			return
		}
		if prev, exists := docRegistry[did]; exists {
			if prev.target != target {
				res.Errors = append(res.Errors, fmt.Sprintf("%s: doc ID collision '%s' (%s vs %s in %s)", src, did, target, prev.target, prev.src))
			}
		} else {
			docRegistry[did] = docRegEntry{target: target, src: src}
		}
	}

	pids := sortedPersonIDs(a.People)

	// 1. Per-person checks
	for _, pid := range pids {
		p := a.People[pid]
		relDir := a.PersonDirs[pid]
		absDir := filepath.Join(a.Root, filepath.FromSlash(relDir))

		if !slugRe.MatchString(pid) {
			res.Errors = append(res.Errors, fmt.Sprintf("%s: id '%s' violates slug pattern", relDir, pid))
		}
		if strings.TrimSpace(p.Name.Full) == "" {
			res.Errors = append(res.Errors, fmt.Sprintf("%s: missing required field 'name.full'", relDir))
		}
		if !slices.Contains(a.Schema.Enums.Sex, p.Sex) {
			res.Errors = append(res.Errors, fmt.Sprintf("%s: invalid sex '%s'", relDir, p.Sex))
		}
		if !slices.Contains(a.Schema.Enums.Living, p.Living) {
			res.Errors = append(res.Errors, fmt.Sprintf("%s: invalid living '%s'", relDir, p.Living))
		}
		if !slices.Contains(a.Schema.Enums.Status, p.Status) {
			res.Errors = append(res.Errors, fmt.Sprintf("%s: invalid status '%s'", relDir, p.Status))
		}
		if p.Privacy != "" && !slices.Contains(a.Schema.Enums.Privacy, p.Privacy) {
			res.Errors = append(res.Errors, fmt.Sprintf("%s: invalid privacy '%s'", relDir, p.Privacy))
		}
		if !slices.Contains(a.Schema.Enums.BloodlineScope, p.Bloodline.Scope) {
			res.Errors = append(res.Errors, fmt.Sprintf("%s: invalid bloodline.scope '%s'", relDir, p.Bloodline.Scope))
		}
		if !allowedBranches[p.Bloodline.Branch] {
			res.Errors = append(res.Errors, fmt.Sprintf("%s: invalid bloodline.branch '%s'", relDir, p.Bloodline.Branch))
		}

		if p.Portrait != "" {
			fp := filepath.Clean(filepath.Join(absDir, p.Portrait))
			if !fileExists(fp) {
				res.Errors = append(res.Errors, fmt.Sprintf("%s: missing portrait file '%s'", relDir, p.Portrait))
			}
		}

		ownedFiles := map[string]bool{}
		for _, doc := range p.Docs {
			target := canonicalTarget(absDir, doc.File, doc.Ref, doc.URL, doc.Title, doc.ExportOmitted)
			registerDocID(doc.ID, target, relDir)
			if doc.Type != "" && !slices.Contains(a.Schema.Enums.DocType, doc.Type) {
				res.Errors = append(res.Errors, fmt.Sprintf("%s: doc %s invalid type '%s'", relDir, doc.ID, doc.Type))
			}
			if doc.File != "" {
				fp := filepath.Clean(filepath.Join(absDir, doc.File))
				ownedFiles[filepath.Base(fp)] = true
				if !fileExists(fp) {
					res.Errors = append(res.Errors, fmt.Sprintf("%s: doc %s missing local file '%s'", relDir, doc.ID, doc.File))
				} else if checkSHA && doc.SHA256 != "" {
					actual, err := SHA256File(fp)
					if err != nil || (actual != doc.SHA256 && !strings.HasPrefix(actual, doc.SHA256)) {
						res.Errors = append(res.Errors, fmt.Sprintf("%s: doc %s sha256 mismatch", relDir, doc.ID))
					}
				}
			}
			if doc.Ref != "" {
				fp := filepath.Clean(filepath.Join(absDir, doc.Ref))
				if !fileExists(fp) {
					res.Errors = append(res.Errors, fmt.Sprintf("%s: doc %s missing ref '%s'", relDir, doc.ID, doc.Ref))
				}
			}
			if doc.URL != "" && !strings.HasPrefix(doc.URL, "http://") && !strings.HasPrefix(doc.URL, "https://") {
				fp := filepath.Clean(filepath.Join(absDir, doc.URL))
				relURL, _ := filepath.Rel(a.Root, fp)
				optional := strings.HasPrefix(filepath.ToSlash(relURL), "context/") && !dirExists(filepath.Join(a.Root, "context"))
				if !optional && !fileExists(fp) {
					res.Errors = append(res.Errors, fmt.Sprintf("%s: doc %s missing local url '%s'", relDir, doc.ID, doc.URL))
				}
			}
		}

		for _, cl := range p.Claims {
			if cl.ID == "" {
				continue
			}
			srcs := append([]string(nil), cl.Sources...)
			sort.Strings(srcs)
			key := strings.Join(srcs, ",")
			if prev, exists := claimRegistry[cl.ID]; exists {
				if prev.ctype != cl.Type || prev.sources != key {
					res.Errors = append(res.Errors, fmt.Sprintf("%s: claim ID collision '%s' (vs %s)", relDir, cl.ID, prev.src))
				}
			} else {
				claimRegistry[cl.ID] = claimRegEntry{ctype: cl.Type, sources: key, src: relDir}
			}
		}

		docsDir := filepath.Join(absDir, "docs")
		if entries, err := os.ReadDir(docsDir); err == nil {
			for _, e := range entries {
				if strings.HasPrefix(e.Name(), ".") || e.IsDir() {
					continue
				}
				if !ownedFiles[e.Name()] {
					res.Warnings = append(res.Warnings, fmt.Sprintf("%s/docs/%s is not listed in data.yaml docs[]", relDir, e.Name()))
				}
			}
		}
	}

	// 2. Cross-person relationships & tree_parent cycles
	for _, pid := range pids {
		p := a.People[pid]
		relDir := a.PersonDirs[pid]
		if p.Relations != nil {
			checkParent := func(role string, ref *RelRef) {
				if ref == nil || ref.ID == "" {
					return
				}
				parent, ok := a.People[ref.ID]
				if !ok {
					res.Errors = append(res.Errors, fmt.Sprintf("%s: relations.%s '%s' not found", relDir, role, ref.ID))
					return
				}
				found := false
				if parent.Relations != nil {
					for _, ch := range parent.Relations.Children {
						if ch.ID == pid {
							found = true
							break
						}
					}
				}
				if !found {
					res.Warnings = append(res.Warnings, fmt.Sprintf("%s: %s '%s' does not list '%s' in children[]", relDir, role, ref.ID, pid))
				}
			}
			checkParent("father", p.Relations.Father)
			checkParent("mother", p.Relations.Mother)

			for _, sp := range p.Relations.Spouses {
				other, ok := a.People[sp.ID]
				if !ok {
					res.Errors = append(res.Errors, fmt.Sprintf("%s: spouse '%s' not found", relDir, sp.ID))
					continue
				}
				back := false
				if other.Relations != nil {
					for _, x := range other.Relations.Spouses {
						if x.ID == pid {
							back = true
							break
						}
					}
				}
				if !back {
					res.Warnings = append(res.Warnings, fmt.Sprintf("%s: spouse '%s' missing reciprocal spouse link", relDir, sp.ID))
				}
			}
			for _, ch := range p.Relations.Children {
				if _, ok := a.People[ch.ID]; !ok {
					res.Errors = append(res.Errors, fmt.Sprintf("%s: child '%s' not found", relDir, ch.ID))
				}
			}
			for _, sb := range p.Relations.Siblings {
				if _, ok := a.People[sb.ID]; !ok {
					res.Errors = append(res.Errors, fmt.Sprintf("%s: sibling '%s' not found", relDir, sb.ID))
				}
			}
		}

		if p.Site != nil && p.Site.TreeParent != "" {
			if _, ok := a.People[p.Site.TreeParent]; !ok {
				res.Errors = append(res.Errors, fmt.Sprintf("%s: site.tree_parent '%s' not found", relDir, p.Site.TreeParent))
			}
		}
	}

	for _, pid := range pids {
		seen := map[string]bool{}
		cur := pid
		for cur != "" {
			if seen[cur] {
				res.Errors = append(res.Errors, fmt.Sprintf("Cycle detected in site.tree_parent involving '%s'", cur))
				break
			}
			seen[cur] = true
			p := a.People[cur]
			if p == nil || p.Site == nil {
				break
			}
			cur = p.Site.TreeParent
		}
	}

	// 2b. Biological bounds, living privacy & pre-1918 calendar hygiene
	fuzzy := map[string]bool{"circa": true, "before": true, "after": true, "range": true}
	for _, pid := range pids {
		p := a.People[pid]
		relDir := a.PersonDirs[pid]

		var by, dy *int
		if p.Birth != nil {
			by = p.Birth.Year
		}
		if p.Death != nil {
			dy = p.Death.Year
		}
		if by != nil && dy != nil {
			if *dy < *by {
				res.Errors = append(res.Errors, fmt.Sprintf("%s: death.year (%d) is before birth.year (%d)", relDir, *dy, *by))
			} else if (*dy - *by) > 105 {
				res.Warnings = append(res.Warnings, fmt.Sprintf("%s: lifespan %d years (%d–%d) exceeds 105 years", relDir, *dy-*by, *by, *dy))
			}
		}

		if p.Relations != nil && by != nil {
			checkBio := func(role string, ref *RelRef) {
				if ref == nil || ref.ID == "" {
					return
				}
				pd, ok := a.People[ref.ID]
				if !ok {
					return
				}
				var pby, pdy *int
				var pbPrec, pdPrec, pDeathTxt string
				if pd.Birth != nil {
					pby = pd.Birth.Year
					pbPrec = pd.Birth.Precision
				}
				if pd.Death != nil {
					pdy = pd.Death.Year
					pdPrec = pd.Death.Precision
					pDeathTxt = strings.ToLower(pd.Death.Date)
				}
				bPrec := ""
				if p.Birth != nil {
					bPrec = p.Birth.Precision
				}
				uncertain := p.Status != "confirmed" || pd.Status != "confirmed" ||
					ref.Status == "hypothesis" || ref.Status == "candidate" ||
					fuzzy[bPrec] || fuzzy[pbPrec] || fuzzy[pdPrec]

				if pby != nil {
					age := *by - *pby
					minAge := 14
					if role == "mother" {
						minAge = 13
					}
					if age < minAge {
						msg := fmt.Sprintf("%s: %s '%s' age %d at child birth (%d -> %d) is < %d", relDir, role, ref.ID, age, *pby, *by, minAge)
						if uncertain {
							res.Warnings = append(res.Warnings, msg)
						} else {
							res.Errors = append(res.Errors, msg)
						}
					} else if role == "mother" && age > 52 {
						res.Warnings = append(res.Warnings, fmt.Sprintf("%s: mother '%s' age %d at child birth (%d -> %d) > 52", relDir, ref.ID, age, *pby, *by))
					} else if role == "father" && age > 75 {
						res.Warnings = append(res.Warnings, fmt.Sprintf("%s: father '%s' age %d at child birth (%d -> %d) > 75", relDir, ref.ID, age, *pby, *by))
					}
				}
				if pdy != nil && !strings.HasPrefix(pDeathTxt, "после ") && !strings.HasPrefix(pDeathTxt, "after ") {
					limit := *pdy
					if role == "father" {
						limit = *pdy + 1
					}
					if *by > limit {
						msg := fmt.Sprintf("%s: child born (%d) after %s '%s' death (%d)", relDir, *by, role, ref.ID, *pdy)
						if uncertain {
							res.Warnings = append(res.Warnings, msg)
						} else {
							res.Errors = append(res.Errors, msg)
						}
					}
				}
			}
			checkBio("father", p.Relations.Father)
			checkBio("mother", p.Relations.Mother)
		}

		priv := p.Privacy
		if priv == "" {
			priv = "public"
		}
		if IsPresumedLiving(p, currentYear, cutoff) && priv == "public" {
			res.Warnings = append(res.Warnings, fmt.Sprintf("%s: living/presumed-living person (living=%s) has privacy='public'", relDir, p.Living))
		}

		if p.Birth != nil && p.Birth.Year != nil && *p.Birth.Year < 1918 &&
			(p.Birth.Precision == "exact" || p.Birth.Precision == "month") &&
			p.Birth.Calendar == "gregorian" {
			btxt := strings.ToLower(p.Birth.Date)
			hasStyle := false
			for _, tok := range []string{"н. ст.", "н.ст.", "нов.", "ст. ст.", "ст.ст.", "григ"} {
				if strings.Contains(btxt, tok) {
					hasStyle = true
					break
				}
			}
			if !hasStyle {
				res.Warnings = append(res.Warnings, fmt.Sprintf("%s: pre-1918 %s birth (%s) has calendar='gregorian' without style note", relDir, p.Birth.Precision, p.Birth.Date))
			}
		}
	}

	// 3. Validate unclassified/
	unclDir := filepath.Join(a.Root, "unclassified")
	listedUncl := map[string]bool{}
	for _, item := range a.Unclassified.Docs {
		target := canonicalTarget(unclDir, item.File, "", item.URL, item.Title, item.ExportOmitted)
		registerDocID(item.ID, target, "unclassified/index.yaml")
		if item.File == "" {
			if item.ExportOmitted != nil {
				continue
			}
			res.Errors = append(res.Errors, fmt.Sprintf("unclassified item %s missing 'file'", item.ID))
			continue
		}
		listedUncl[item.File] = true
		fp := filepath.Join(unclDir, item.File)
		if !fileExists(fp) {
			res.Errors = append(res.Errors, fmt.Sprintf("unclassified/%s listed in index.yaml does not exist", item.File))
		} else if checkSHA && item.SHA256 != "" {
			actual, err := SHA256File(fp)
			if err != nil || (actual != item.SHA256 && !strings.HasPrefix(actual, item.SHA256)) {
				res.Errors = append(res.Errors, fmt.Sprintf("unclassified/%s: sha256 mismatch", item.File))
			}
		}
	}

	if entries, err := os.ReadDir(unclDir); err == nil {
		for _, e := range entries {
			if e.Name() == "index.yaml" || strings.HasPrefix(e.Name(), ".") || e.IsDir() {
				continue
			}
			if !listedUncl[e.Name()] {
				res.Warnings = append(res.Warnings, fmt.Sprintf("unclassified/%s is not registered in unclassified/index.yaml", e.Name()))
			}
		}
	}

	return res
}

func sortedPersonIDs(m map[string]*Person) []string {
	ids := make([]string, 0, len(m))
	for k := range m {
		ids = append(ids, k)
	}
	sort.Strings(ids)
	return ids
}
