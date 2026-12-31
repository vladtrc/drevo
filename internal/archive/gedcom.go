package archive

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
)

var gedMonths = []string{"", "JAN", "FEB", "MAR", "APR", "MAY", "JUN", "JUL", "AUG", "SEP", "OCT", "NOV", "DEC"}

var ruMonths = map[string]int{
	"январ": 1, "феврал": 2, "март": 3, "апрел": 4, "ма": 5, "июн": 6,
	"июл": 7, "август": 8, "сентябр": 9, "октябр": 10, "ноябр": 11, "декабр": 12,
}

var gedMonthToNum = map[string]string{
	"JAN": "01", "FEB": "02", "MAR": "03", "APR": "04", "MAY": "05", "JUN": "06",
	"JUL": "07", "AUG": "08", "SEP": "09", "OCT": "10", "NOV": "11", "DEC": "12",
}

var translitMap = map[rune]string{
	'а': "a", 'б': "b", 'в': "v", 'г': "g", 'д': "d", 'е': "e", 'ё': "e",
	'ж': "zh", 'з': "z", 'и': "i", 'й': "y", 'к': "k", 'л': "l", 'м': "m",
	'н': "n", 'о': "o", 'п': "p", 'р': "r", 'с': "s", 'т': "t", 'у': "u",
	'ф': "f", 'х': "kh", 'ц': "ts", 'ч': "ch", 'ш': "sh", 'щ': "shch",
	'ъ': "", 'ы': "y", 'ь': "", 'э': "e", 'ю': "yu", 'я': "ya",
	'і': "i", 'ї': "yi", 'є': "ye", 'ґ': "g",
}

var DefaultBranchPalette = []string{"#385a8a", "#b87429", "#3c7250", "#7a496b", "#4d7c8a", "#9c524b"}

var (
	reSpace     = regexp.MustCompile(`\s+`)
	reNonAlnum  = regexp.MustCompile(`[^A-Za-z0-9_]`)
	reParen     = regexp.MustCompile(`\([^)]*\)`)
	reISORange  = regexp.MustCompile(`\b(\d{4})-(\d{2})-(\d{2})\s*\.\.\s*(\d{4})-(\d{2})-(\d{2})\b`)
	reISO       = regexp.MustCompile(`\b(\d{4})-(\d{2})-(\d{2})\b`)
	reDMY       = regexp.MustCompile(`\b(\d{1,2})\.(\d{2})\.(\d{4})\b`)
	reYM        = regexp.MustCompile(`\b(\d{4})-(\d{2})\b`)
	reYYYYRange = regexp.MustCompile(`\b(1[5-9]\d{2}|20\d{2})\s*[–\-]\s*(1[5-9]\d{2}|20\d{2})\b`)
	reYear4     = regexp.MustCompile(`\b(1[5-9]\d{2}|20\d{2})\b`)
	reRuDate    = regexp.MustCompile(`\b(\d{1,2})\s+([а-яё]+)\s+(\d{4})\b`)
	reGedLine   = regexp.MustCompile(`^(\d+)\s+(?:(@[^@]+@)\s+)?([A-Z0-9_]+)(?:\s+(.*))?$`)
	reGedFull   = regexp.MustCompile(`^(\d{1,2})\s+([A-Z]{3})\s+(\d{4})$`)
	reGedYM     = regexp.MustCompile(`^([A-Z]{3})\s+(\d{4})$`)
	reSlashSur  = regexp.MustCompile(`/([^/]*)/`)
	reSlugValid = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)
	reDashRun   = regexp.MustCompile(`-+`)
	reHTTPURL   = regexp.MustCompile(`https?://\S+`)
)

func Slugify(text, fallback string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(strings.TrimSpace(text)) {
		if tr, ok := translitMap[r]; ok {
			b.WriteString(tr)
		} else if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
		} else {
			b.WriteByte('-')
		}
	}
	s := strings.Trim(reDashRun.ReplaceAllString(b.String(), "-"), "-")
	if s == "" {
		return fallback
	}
	return s
}

func cleanGedLine(s string, limit int) string {
	out := strings.TrimSpace(reSpace.ReplaceAllString(s, " "))
	runes := []rune(out)
	if len(runes) > limit {
		return string(runes[:limit])
	}
	return out
}

func sourXref(docID string) string {
	c := reNonAlnum.ReplaceAllString(docID, "")
	if c == "" {
		return ""
	}
	return "@S" + c + "@"
}

func FormatGedcomDate(ev *EventInfo) (string, string) {
	if ev == nil {
		return "", ""
	}
	raw := strings.TrimSpace(ev.Date)
	low := strings.ToLower(raw)
	isJul := ev.Calendar == "julian" || strings.Contains(low, "ст. ст.") || strings.Contains(low, "ст.ст.")
	calPrefix := ""
	if isJul {
		calPrefix = "@#DJULIAN@ "
	}

	core := strings.TrimSpace(reParen.ReplaceAllString(raw, ""))
	coreLow := strings.ToLower(core)

	if m := reISORange.FindStringSubmatch(core); m != nil {
		y1, mo1, da1 := atoi(m[1]), atoi(m[2]), atoi(m[3])
		y2, mo2, da2 := atoi(m[4]), atoi(m[5]), atoi(m[6])
		if mo1 >= 1 && mo1 <= 12 && da1 >= 1 && da1 <= 31 && mo2 >= 1 && mo2 <= 12 && da2 >= 1 && da2 <= 31 {
			return fmt.Sprintf("BET %s%d %s %d AND %s%d %s %d", calPrefix, da1, gedMonths[mo1], y1, calPrefix, da2, gedMonths[mo2], y2), cleanGedLine(raw, 240)
		}
	}

	exact := ""
	if m := reISO.FindStringSubmatch(core); m != nil {
		y, mo, da := atoi(m[1]), atoi(m[2]), atoi(m[3])
		if mo >= 1 && mo <= 12 && da >= 1 && da <= 31 {
			exact = fmt.Sprintf("%d %s %d", da, gedMonths[mo], y)
		}
	} else if m := reDMY.FindStringSubmatch(core); m != nil {
		da, mo, y := atoi(m[1]), atoi(m[2]), atoi(m[3])
		if mo >= 1 && mo <= 12 && da >= 1 && da <= 31 {
			exact = fmt.Sprintf("%d %s %d", da, gedMonths[mo], y)
		}
	} else if m := reRuDate.FindStringSubmatch(coreLow); m != nil {
		da, mword, y := atoi(m[1]), m[2], atoi(m[3])
		for stem, mo := range ruMonths {
			if strings.HasPrefix(mword, stem) && da >= 1 && da <= 31 {
				exact = fmt.Sprintf("%d %s %d", da, gedMonths[mo], y)
				break
			}
		}
	} else if m := reYM.FindStringSubmatch(core); m != nil && !reYYYYRange.MatchString(core) {
		y, mo := atoi(m[1]), atoi(m[2])
		if mo >= 1 && mo <= 12 {
			exact = fmt.Sprintf("%s %d", gedMonths[mo], y)
		}
	}

	isBefore := ev.Precision == "before" || strings.HasPrefix(coreLow, "до ") || strings.HasPrefix(coreLow, "before ")
	isAfter := ev.Precision == "after" || strings.HasPrefix(coreLow, "после ") || strings.HasPrefix(coreLow, "after ")
	mRange := reYYYYRange.FindStringSubmatch(core)
	isCirca := ev.Precision == "circa" || strings.HasPrefix(coreLow, "~") || strings.HasPrefix(coreLow, "ок.") || strings.HasPrefix(coreLow, "около ") || strings.HasPrefix(coreLow, "abt ")

	yearStr := ""
	if m := reYear4.FindStringSubmatch(core); m != nil {
		yearStr = m[1]
	} else if ev.Year != nil {
		yearStr = strconv.Itoa(*ev.Year)
	}

	ged := ""
	switch {
	case isBefore:
		t := exact
		if t == "" {
			t = yearStr
		}
		if t != "" {
			ged = "BEF " + calPrefix + t
		}
	case isAfter:
		t := exact
		if t == "" {
			t = yearStr
		}
		if t != "" {
			ged = "AFT " + calPrefix + t
		}
	case exact != "" && mRange == nil:
		if isCirca {
			ged = "ABT " + calPrefix + exact
		} else {
			ged = calPrefix + exact
		}
	case mRange != nil:
		y1, y2 := atoi(mRange[1]), atoi(mRange[2])
		if y1 < y2 {
			ged = fmt.Sprintf("BET %s%d AND %s%d", calPrefix, y1, calPrefix, y2)
		} else {
			ged = fmt.Sprintf("ABT %s%d", calPrefix, y1)
		}
	case isCirca && yearStr != "":
		ged = "ABT " + calPrefix + yearStr
	case ev.Year != nil:
		ged = fmt.Sprintf("%s%d", calPrefix, *ev.Year)
	case yearStr != "":
		ged = calPrefix + yearStr
	}

	note := ""
	if raw != "" {
		yrVal := ""
		if ev.Year != nil {
			yrVal = strconv.Itoa(*ev.Year)
		}
		if ged == "" || (raw != yrVal && raw != ged) {
			note = cleanGedLine(raw, 240)
		}
	}
	return ged, note
}

// ExportGEDCOM builds a valid UTF-8 GEDCOM 5.5.1 file from confirmed persons.
func ExportGEDCOM(a *Archive, publicOnly, bloodlineOnly bool) (string, int, int) {
	curYear := time.Now().Year()
	cutoff := a.Config.Privacy.CutoffYears()

	confirmed := map[string]*Person{}
	for pid, p := range a.People {
		if p.Status != "confirmed" {
			continue
		}
		if bloodlineOnly && (p.Bloodline.Scope == "inlaw" || p.Bloodline.Scope == "godparent") {
			continue
		}
		confirmed[pid] = p
	}
	pids := sortedPersonIDs(confirmed)
	slugToGID := make(map[string]string, len(pids))
	for i, s := range pids {
		slugToGID[s] = fmt.Sprintf("@I%d@", i+1)
	}

	lines := []string{
		"0 HEAD",
		"1 SOUR DREVO",
		"2 NAME Drevo — Семейный архив (Person-Bundle YAML)",
		"1 GEDC",
		"2 VERS 5.5.1",
		"2 FORM LINEAGE-LINKED",
		"1 CHAR UTF-8",
		"1 LANG Russian",
	}

	type famKey struct{ husb, wife string }
	fams := map[famKey]map[string]bool{}
	for _, s := range pids {
		p := confirmed[s]
		if p.Relations == nil {
			continue
		}
		var fs, ms string
		if p.Relations.Father != nil {
			if _, ok := confirmed[p.Relations.Father.ID]; ok {
				fs = p.Relations.Father.ID
			}
		}
		if p.Relations.Mother != nil {
			if _, ok := confirmed[p.Relations.Mother.ID]; ok {
				ms = p.Relations.Mother.ID
			}
		}
		if fs != "" || ms != "" {
			k := famKey{fs, ms}
			if fams[k] == nil {
				fams[k] = map[string]bool{}
			}
			fams[k][s] = true
		}
		for _, sp := range p.Relations.Spouses {
			if _, ok := confirmed[sp.ID]; !ok {
				continue
			}
			k := famKey{s, sp.ID}
			if p.Sex != "M" {
				k = famKey{sp.ID, s}
			}
			if fams[k] == nil {
				fams[k] = map[string]bool{}
			}
		}
	}

	hasParentFam := map[string]bool{}
	for _, chs := range fams {
		for ch := range chs {
			hasParentFam[ch] = true
		}
	}

	sibAdj := map[string]map[string]bool{}
	for _, s := range pids {
		sibAdj[s] = map[string]bool{}
	}
	for _, s := range pids {
		if confirmed[s].Relations == nil {
			continue
		}
		for _, sb := range confirmed[s].Relations.Siblings {
			if _, ok := confirmed[sb.ID]; ok && sb.ID != s {
				sibAdj[s][sb.ID] = true
				sibAdj[sb.ID][s] = true
			}
		}
	}

	visited := map[string]bool{}
	var sibFams [][]string
	for _, s := range pids {
		if visited[s] || len(sibAdj[s]) == 0 {
			continue
		}
		comp := map[string]bool{}
		stack := []string{s}
		for len(stack) > 0 {
			cur := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			if comp[cur] {
				continue
			}
			comp[cur] = true
			for nb := range sibAdj[cur] {
				if !comp[nb] {
					stack = append(stack, nb)
				}
			}
		}
		needsFam := false
		members := make([]string, 0, len(comp))
		for m := range comp {
			visited[m] = true
			members = append(members, m)
			if !hasParentFam[m] {
				needsFam = true
			}
		}
		if needsFam {
			sort.Strings(members)
			sibFams = append(sibFams, members)
		}
	}

	type famRecord struct {
		fid, husb, wife string
		children        []string
	}
	famKeys := make([]famKey, 0, len(fams))
	for k := range fams {
		famKeys = append(famKeys, k)
	}
	sort.Slice(famKeys, func(i, j int) bool {
		if famKeys[i].husb != famKeys[j].husb {
			return famKeys[i].husb < famKeys[j].husb
		}
		return famKeys[i].wife < famKeys[j].wife
	})

	var famList []famRecord
	childToFams := map[string][]string{}
	spouseToFams := map[string][]string{}
	famIdx := 0
	for _, k := range famKeys {
		famIdx++
		fid := fmt.Sprintf("@F%d@", famIdx)
		chs := make([]string, 0, len(fams[k]))
		for c := range fams[k] {
			chs = append(chs, c)
		}
		sort.Strings(chs)
		famList = append(famList, famRecord{fid: fid, husb: k.husb, wife: k.wife, children: chs})
		if k.husb != "" {
			spouseToFams[k.husb] = append(spouseToFams[k.husb], fid)
		}
		if k.wife != "" {
			spouseToFams[k.wife] = append(spouseToFams[k.wife], fid)
		}
		for _, ch := range chs {
			childToFams[ch] = append(childToFams[ch], fid)
		}
	}
	for _, chs := range sibFams {
		famIdx++
		fid := fmt.Sprintf("@F%d@", famIdx)
		famList = append(famList, famRecord{fid: fid, children: chs})
		for _, ch := range chs {
			childToFams[ch] = append(childToFams[ch], fid)
		}
	}

	sources := map[string]DocEntry{}
	registerSour := func(doc DocEntry) string {
		sref := sourXref(doc.ID)
		if sref != "" {
			if _, ok := sources[sref]; !ok {
				sources[sref] = doc
			}
		}
		return sref
	}

	isPrivPerson := func(p *Person) bool {
		return publicOnly && (p.Privacy == "restricted" || p.Privacy == "family_only" || IsPresumedLiving(p, curYear, cutoff))
	}

	for _, s := range pids {
		p := confirmed[s]
		gid := slugToGID[s]
		parts := strings.Fields(p.Name.Full)
		gname := p.Name.Full
		if len(parts) >= 2 {
			gname = fmt.Sprintf("%s /%s/", strings.Join(parts[1:], " "), parts[0])
		}
		lines = append(lines,
			fmt.Sprintf("0 %s INDI", gid),
			fmt.Sprintf("1 REFN %s", s),
			fmt.Sprintf("1 NAME %s", gname),
		)
		if p.Sex == "M" || p.Sex == "F" {
			lines = append(lines, fmt.Sprintf("1 SEX %s", p.Sex))
		}
		if isPrivPerson(p) {
			lines = append(lines, "1 RESN privacy", "1 NOTE Приватные данные скрыты (living/restricted).")
		} else {
			var birthSours, deathSours, indiSours []string
			seenS := map[string]bool{}
			for _, doc := range p.Docs {
				sref := registerSour(doc)
				if sref == "" {
					continue
				}
				if !seenS[sref] {
					seenS[sref] = true
					indiSours = append(indiSours, sref)
				}
				if doc.Type == "birth_cert" {
					birthSours = append(birthSours, sref)
				} else if doc.Type == "death_cert" {
					deathSours = append(deathSours, sref)
				}
			}

			bDate, bNote := FormatGedcomDate(p.Birth)
			bPlace := ""
			if p.Birth != nil {
				bPlace = p.Birth.Place
			}
			if bDate != "" || bPlace != "" || bNote != "" {
				lines = append(lines, "1 BIRT")
				if bDate != "" {
					lines = append(lines, "2 DATE "+bDate)
				}
				if bPlace != "" {
					lines = append(lines, "2 PLAC "+cleanGedLine(bPlace, 240))
				}
				if bNote != "" {
					lines = append(lines, "2 NOTE "+bNote)
				}
				for _, sr := range birthSours {
					lines = append(lines, "2 SOUR "+sr)
				}
			}

			dDate, dNote := FormatGedcomDate(p.Death)
			dPlace := ""
			if p.Death != nil {
				dPlace = p.Death.Place
			}
			if dDate != "" || dPlace != "" || dNote != "" {
				lines = append(lines, "1 DEAT")
				if dDate != "" {
					lines = append(lines, "2 DATE "+dDate)
				}
				if dPlace != "" {
					lines = append(lines, "2 PLAC "+cleanGedLine(dPlace, 240))
				}
				if dNote != "" {
					lines = append(lines, "2 NOTE "+dNote)
				}
				for _, sr := range deathSours {
					lines = append(lines, "2 SOUR "+sr)
				}
			} else if p.Living == "deceased" {
				lines = append(lines, "1 DEAT Y")
			}

			if p.Occupation != "" {
				lines = append(lines, "1 OCCU "+cleanGedLine(p.Occupation, 240))
			}
			for _, sr := range indiSours {
				lines = append(lines, "1 SOUR "+sr)
			}
		}

		for _, fid := range childToFams[s] {
			lines = append(lines, "1 FAMC "+fid)
		}
		for _, fid := range spouseToFams[s] {
			lines = append(lines, "1 FAMS "+fid)
		}
		if len(childToFams[s]) == 0 && len(spouseToFams[s]) == 0 && p.Site != nil && p.Site.TreeParent != "" {
			if targetGID, ok := slugToGID[p.Site.TreeParent]; ok {
				rela := "Associate"
				if p.Bloodline.Scope == "godparent" {
					rela = "Godparent"
				}
				lines = append(lines, "1 ASSO "+targetGID, "2 RELA "+rela)
			}
		}
	}

	for _, fr := range famList {
		lines = append(lines, fmt.Sprintf("0 %s FAM", fr.fid))
		if fr.husb != "" {
			lines = append(lines, "1 HUSB "+slugToGID[fr.husb])
		}
		if fr.wife != "" {
			lines = append(lines, "1 WIFE "+slugToGID[fr.wife])
		}
		for _, ch := range fr.children {
			lines = append(lines, "1 CHIL "+slugToGID[ch])
		}
	}

	srefs := make([]string, 0, len(sources))
	for k := range sources {
		srefs = append(srefs, k)
	}
	sort.Strings(srefs)
	for _, sr := range srefs {
		doc := sources[sr]
		title := doc.Title
		if title == "" {
			title = doc.ID
		}
		lines = append(lines, fmt.Sprintf("0 %s SOUR", sr), "1 TITL "+cleanGedLine(title, 240))
		if doc.ArchiveRef != "" {
			lines = append(lines, "1 PUBL "+cleanGedLine(doc.ArchiveRef, 240))
		}
		var parts []string
		if doc.Date != "" {
			parts = append(parts, "Дата: "+doc.Date)
		}
		if strings.HasPrefix(doc.URL, "http://") || strings.HasPrefix(doc.URL, "https://") {
			parts = append(parts, "URL: "+doc.URL)
		}
		if len(parts) > 0 {
			lines = append(lines, "1 NOTE "+cleanGedLine(strings.Join(parts, " | "), 240))
		}
	}
	lines = append(lines, "0 TRLR")
	return strings.Join(lines, "\n") + "\n", len(confirmed), len(famList)
}

// --- GEDCOM 5.5.1 Importer ---

type ImportResult struct {
	Written     int
	ProbandSlug string
	Branches    []string
}

type gedIndi struct {
	xref, refn, sex string
	names           []string
	birth, death    *EventInfo
	hasDeath        bool
	occu, notes     []string
	sours           []string
}

type gedFam struct {
	husb, wife string
	chil       []string
}

type gedSour struct {
	titl, publ, note string
}

func parseGedcomDate(raw string) *EventInfo {
	s := strings.TrimSpace(raw)
	if s == "" {
		return nil
	}
	cal := "gregorian"
	if strings.Contains(strings.ToUpper(s), "@#DJULIAN@") {
		cal = "julian"
		s = strings.TrimSpace(strings.ReplaceAll(strings.ReplaceAll(s, "@#DJULIAN@", ""), "@#Djulian@", ""))
	}
	prec := "year"
	up := strings.ToUpper(s)
	body := s
	switch {
	case strings.HasPrefix(up, "ABT "), strings.HasPrefix(up, "EST "), strings.HasPrefix(up, "CAL "):
		prec = "circa"
		body = strings.TrimSpace(s[4:])
	case strings.HasPrefix(up, "BEF "):
		prec = "before"
		body = strings.TrimSpace(s[4:])
	case strings.HasPrefix(up, "AFT "):
		prec = "after"
		body = strings.TrimSpace(s[4:])
	case strings.HasPrefix(up, "BET ") && strings.Contains(up, " AND "):
		prec = "range"
	}

	years := reYear4.FindAllString(body, -1)
	var yrPtr *int
	if len(years) > 0 {
		y := atoi(years[0])
		yrPtr = &y
	}

	formatted := strings.TrimSpace(raw)
	if m := reGedFull.FindStringSubmatch(strings.ToUpper(body)); m != nil {
		if mo, ok := gedMonthToNum[m[2]]; ok {
			y := atoi(m[3])
			yrPtr = &y
			if prec == "year" {
				prec = "exact"
			}
			formatted = fmt.Sprintf("%02d.%s.%d", atoi(m[1]), mo, y)
			if cal == "julian" {
				formatted += " ст. ст."
			}
		}
	} else if m := reGedYM.FindStringSubmatch(strings.ToUpper(body)); m != nil {
		if mo, ok := gedMonthToNum[m[1]]; ok {
			y := atoi(m[2])
			yrPtr = &y
			if prec == "year" {
				prec = "month"
			}
			formatted = fmt.Sprintf("%d-%s", y, mo)
			if cal == "julian" {
				formatted += " ст. ст."
			}
		}
	} else if prec == "circa" && yrPtr != nil {
		formatted = fmt.Sprintf("~%d", *yrPtr)
	} else if prec == "before" && yrPtr != nil {
		formatted = fmt.Sprintf("до %d", *yrPtr)
	} else if prec == "after" && yrPtr != nil {
		formatted = fmt.Sprintf("после %d", *yrPtr)
	} else if prec == "range" && len(years) >= 2 {
		formatted = fmt.Sprintf("%s–%s", years[0], years[1])
	} else if yrPtr != nil {
		formatted = strconv.Itoa(*yrPtr)
	}

	return &EventInfo{Year: yrPtr, Date: formatted, Calendar: cal, Precision: prec}
}

func parseGedcomName(raw string) PersonName {
	s := strings.TrimSpace(raw)
	sur := ""
	if m := reSlashSur.FindStringSubmatch(s); m != nil {
		sur = strings.TrimSpace(m[1])
	}
	rest := strings.TrimSpace(reSpace.ReplaceAllString(reSlashSur.ReplaceAllString(s, " "), " "))
	parts := strings.Fields(rest)
	given := ""
	patr := ""
	if len(parts) > 0 {
		given = parts[0]
	}
	if len(parts) > 1 {
		patr = strings.Join(parts[1:], " ")
	}
	var fullParts []string
	for _, x := range []string{sur, given, patr} {
		if x != "" {
			fullParts = append(fullParts, x)
		}
	}
	full := strings.Join(fullParts, " ")
	if full == "" {
		full = s
	}
	if full == "" {
		full = "Неизвестный"
	}
	var shortParts []string
	for _, x := range []string{given, sur} {
		if x != "" {
			shortParts = append(shortParts, x)
		}
	}
	short := strings.Join(shortParts, " ")
	if short == "" {
		short = full
	}
	return PersonName{Full: full, Short: short, Surname: sur, Given: given, Patronymic: patr}
}

// ImportGEDCOM parses a GEDCOM 5.5.1 file and writes Person-Bundle YAML cards + archive.yaml.
func ImportGEDCOM(gedPath, root string, clearDemo bool, probandName, title string) (ImportResult, error) {
	raw, err := os.ReadFile(gedPath)
	if err != nil {
		return ImportResult{}, err
	}
	text := strings.TrimPrefix(string(raw), "\xef\xbb\xbf")

	indis := map[string]*gedIndi{}
	fams := map[string]*gedFam{}
	sours := map[string]*gedSour{}

	var curType, curSub string
	var curIndi *gedIndi
	var curFam *gedFam
	var curSour *gedSour

	for _, line := range strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		m := reGedLine.FindStringSubmatch(line)
		if m == nil {
			continue
		}
		lvl := atoi(m[1])
		xref, tag, val := m[2], m[3], strings.TrimSpace(m[4])
		if lvl == 0 {
			curType, curSub, curIndi, curFam, curSour = "", "", nil, nil, nil
			switch tag {
			case "INDI":
				if xref != "" {
					curType = "INDI"
					curIndi = &gedIndi{xref: xref, sex: "U"}
					indis[xref] = curIndi
				}
			case "FAM":
				if xref != "" {
					curType = "FAM"
					curFam = &gedFam{}
					fams[xref] = curFam
				}
			case "SOUR":
				if xref != "" {
					curType = "SOUR"
					curSour = &gedSour{}
					sours[xref] = curSour
				}
			}
			continue
		}

		switch curType {
		case "INDI":
			if lvl == 1 {
				curSub = tag
				switch tag {
				case "NAME":
					curIndi.names = append(curIndi.names, val)
				case "SEX":
					if val == "M" || val == "F" || val == "U" {
						curIndi.sex = val
					}
				case "REFN":
					curIndi.refn = val
				case "DEAT":
					curIndi.hasDeath = true
				case "OCCU":
					if val != "" {
						curIndi.occu = append(curIndi.occu, val)
					}
				case "NOTE":
					if val != "" {
						curIndi.notes = append(curIndi.notes, val)
					}
				case "SOUR":
					if val != "" {
						curIndi.sours = append(curIndi.sours, val)
					}
				}
			} else if lvl == 2 {
				if curSub == "BIRT" {
					if curIndi.birth == nil {
						curIndi.birth = &EventInfo{}
					}
					if tag == "DATE" {
						if ev := parseGedcomDate(val); ev != nil {
							ev.Place = curIndi.birth.Place
							curIndi.birth = ev
						}
					} else if tag == "PLAC" {
						curIndi.birth.Place = val
					} else if tag == "SOUR" && val != "" {
						curIndi.sours = append(curIndi.sours, val)
					}
				} else if curSub == "DEAT" {
					if curIndi.death == nil {
						curIndi.death = &EventInfo{}
					}
					if tag == "DATE" {
						if ev := parseGedcomDate(val); ev != nil {
							ev.Place = curIndi.death.Place
							curIndi.death = ev
						}
					} else if tag == "PLAC" {
						curIndi.death.Place = val
					} else if tag == "SOUR" && val != "" {
						curIndi.sours = append(curIndi.sours, val)
					}
				} else if curSub == "NOTE" && (tag == "CONT" || tag == "CONC") && len(curIndi.notes) > 0 {
					sep := ""
					if tag == "CONT" {
						sep = "\n"
					}
					curIndi.notes[len(curIndi.notes)-1] += sep + val
				}
			}
		case "FAM":
			if lvl == 1 {
				switch tag {
				case "HUSB":
					curFam.husb = val
				case "WIFE":
					curFam.wife = val
				case "CHIL":
					curFam.chil = append(curFam.chil, val)
				}
			}
		case "SOUR":
			if lvl == 1 {
				switch tag {
				case "TITL":
					curSour.titl = val
				case "PUBL":
					curSour.publ = val
				case "NOTE":
					curSour.note = val
				}
			}
		}
	}

	if len(indis) == 0 {
		return ImportResult{}, fmt.Errorf("в файле %s не найдено ни одной записи INDI", gedPath)
	}

	xrefs := make([]string, 0, len(indis))
	for x := range indis {
		xrefs = append(xrefs, x)
	}
	sort.Strings(xrefs)

	usedSlugs := map[string]bool{}
	xrefToSlug := map[string]string{}
	slugToXref := map[string]string{}
	parsedNames := map[string]PersonName{}

	for _, x := range xrefs {
		rec := indis[x]
		rawNm := ""
		if len(rec.names) > 0 {
			rawNm = rec.names[0]
		}
		nm := parseGedcomName(rawNm)
		parsedNames[x] = nm
		cand := ""
		if rec.refn != "" && reSlugValid.MatchString(rec.refn) {
			cand = rec.refn
		} else {
			sur := Slugify(nm.Surname, "person")
			giv := Slugify(nm.Given, "x")
			if rec.birth != nil && rec.birth.Year != nil {
				cand = fmt.Sprintf("%s-%s-%d", sur, giv, *rec.birth.Year)
			} else {
				cand = fmt.Sprintf("%s-%s", sur, giv)
			}
		}
		slug := cand
		for idx := 2; usedSlugs[slug]; idx++ {
			slug = fmt.Sprintf("%s-%d", cand, idx)
		}
		usedSlugs[slug] = true
		xrefToSlug[x] = slug
		slugToXref[slug] = x
	}

	fatherOf := map[string]string{}
	motherOf := map[string]string{}
	childrenOf := map[string][]string{}
	spousesOf := map[string][]string{}
	siblingsOf := map[string][]string{}
	addUniq := func(m map[string][]string, k, v string) {
		for _, ex := range m[k] {
			if ex == v {
				return
			}
		}
		m[k] = append(m[k], v)
	}

	for _, fam := range fams {
		h := xrefToSlug[fam.husb]
		w := xrefToSlug[fam.wife]
		if h != "" && w != "" {
			addUniq(spousesOf, h, w)
			addUniq(spousesOf, w, h)
		}
		var chs []string
		for _, cx := range fam.chil {
			if cs := xrefToSlug[cx]; cs != "" {
				chs = append(chs, cs)
				if h != "" {
					if fatherOf[cs] == "" {
						fatherOf[cs] = h
					}
					addUniq(childrenOf, h, cs)
				}
				if w != "" {
					if motherOf[cs] == "" {
						motherOf[cs] = w
					}
					addUniq(childrenOf, w, cs)
				}
			}
		}
		if len(chs) > 1 {
			for _, a := range chs {
				for _, b := range chs {
					if a != b {
						addUniq(siblingsOf, a, b)
					}
				}
			}
		}
	}

	allSlugs := make([]string, 0, len(usedSlugs))
	for s := range usedSlugs {
		allSlugs = append(allSlugs, s)
	}
	sort.Strings(allSlugs)

	scoreBetter := func(a, b string) bool {
		hp := func(s string) int {
			if fatherOf[s] != "" || motherOf[s] != "" {
				return 1
			}
			return 0
		}
		nc := func(s string) int {
			if len(childrenOf[s]) == 0 {
				return 1
			}
			return 0
		}
		by := func(s string) int {
			if r := indis[slugToXref[s]]; r.birth != nil && r.birth.Year != nil {
				return *r.birth.Year
			}
			return 0
		}
		if hp(a) != hp(b) {
			return hp(a) > hp(b)
		}
		if nc(a) != nc(b) {
			return nc(a) > nc(b)
		}
		if by(a) != by(b) {
			return by(a) > by(b)
		}
		return a > b
	}

	pickBest := func(candidates []string) string {
		best := candidates[0]
		for _, c := range candidates[1:] {
			if scoreBetter(c, best) {
				best = c
			}
		}
		return best
	}

	probandSlug := ""
	if probandName != "" {
		needle := normalizeSearch(probandName)
		var matches []string
		for _, s := range allSlugs {
			if strings.Contains(normalizeSearch(parsedNames[slugToXref[s]].Full), needle) {
				matches = append(matches, s)
			}
		}
		if len(matches) > 0 {
			probandSlug = pickBest(matches)
		}
	}
	if probandSlug == "" {
		probandSlug = pickBest(allSlugs)
	}

	// Direct ancestors & generations
	genOf := map[string]int{probandSlug: 1}
	directSet := map[string]bool{probandSlug: true}
	q := []string{probandSlug}
	for len(q) > 0 {
		cur := q[0]
		q = q[1:]
		for _, par := range []string{fatherOf[cur], motherOf[cur]} {
			if par != "" && genOf[par] == 0 {
				genOf[par] = genOf[cur] + 1
				directSet[par] = true
				q = append(q, par)
			}
		}
	}

	branchCfg := map[string]BranchConfig{}
	var branchOrder []string
	branchOf := map[string]string{probandSlug: "proband"}

	registerBranch := func(personSlug string) string {
		nm := parsedNames[slugToXref[personSlug]]
		rawSur := nm.Surname
		if rawSur == "" {
			rawSur = strings.Fields(nm.Full)[0]
		}
		bkey := Slugify(rawSur, "rod")
		if bkey == "proband" {
			bkey = "main"
		}
		if _, ok := branchCfg[bkey]; !ok {
			sub := "Родовая ветвь"
			if r := indis[slugToXref[personSlug]]; r.birth != nil && r.birth.Place != "" {
				sub = r.birth.Place
			}
			branchCfg[bkey] = BranchConfig{
				Name:  rawSur,
				Sub:   sub,
				Color: DefaultBranchPalette[len(branchOrder)%len(DefaultBranchPalette)],
			}
			branchOrder = append(branchOrder, bkey)
		}
		return bkey
	}

	pFather, pMother := fatherOf[probandSlug], motherOf[probandSlug]
	var seeds []string
	for _, par := range []string{pFather, pMother} {
		if par != "" {
			for _, gp := range []string{fatherOf[par], motherOf[par]} {
				if gp != "" {
					seeds = append(seeds, gp)
				}
			}
		}
	}
	if len(seeds) == 0 {
		for _, par := range []string{pFather, pMother} {
			if par != "" {
				seeds = append(seeds, par)
			}
		}
	}

	for _, seed := range seeds {
		bkey := registerBranch(seed)
		branchOf[seed] = bkey
		sq := []string{seed}
		for len(sq) > 0 {
			cur := sq[0]
			sq = sq[1:]
			for _, par := range []string{fatherOf[cur], motherOf[cur]} {
				if par != "" && branchOf[par] == "" {
					branchOf[par] = bkey
					sq = append(sq, par)
				}
			}
		}
	}
	if pFather != "" && branchOf[pFather] == "" {
		if b := branchOf[fatherOf[pFather]]; b != "" {
			branchOf[pFather] = b
		} else {
			branchOf[pFather] = registerBranch(pFather)
		}
	}
	if pMother != "" && branchOf[pMother] == "" {
		if b := branchOf[fatherOf[pMother]]; b != "" {
			branchOf[pMother] = b
		} else {
			branchOf[pMother] = registerBranch(pMother)
		}
	}
	if len(branchOrder) == 0 {
		registerBranch(probandSlug)
	}
	defaultBranch := branchOrder[0]

	for {
		changed := false
		for _, s := range allSlugs {
			if branchOf[s] != "" {
				continue
			}
			cands := append([]string{fatherOf[s], motherOf[s]}, siblingsOf[s]...)
			cands = append(cands, childrenOf[s]...)
			cands = append(cands, spousesOf[s]...)
			for _, rel := range cands {
				if rel != "" && branchOf[rel] != "" && branchOf[rel] != "proband" {
					branchOf[s] = branchOf[rel]
					changed = true
					break
				}
			}
		}
		if !changed {
			break
		}
	}
	for _, s := range allSlugs {
		if branchOf[s] == "" {
			branchOf[s] = defaultBranch
		}
	}

	peopleRoot := filepath.Join(root, "people")
	if clearDemo {
		_ = os.RemoveAll(peopleRoot)
	}
	if err := os.MkdirAll(peopleRoot, 0o755); err != nil {
		return ImportResult{}, err
	}

	curYear := time.Now().Year()
	for _, s := range allSlugs {
		rec := indis[slugToXref[s]]
		nm := parsedNames[slugToXref[s]]
		var by *int
		if rec.birth != nil {
			by = rec.birth.Year
		}
		hasDeath := rec.hasDeath || rec.death != nil
		living, priv := "unknown", "restricted"
		if hasDeath || (by != nil && *by < curYear-DefaultLivingCutoffYears) {
			living, priv = "deceased", "public"
		} else if by != nil && *by >= curYear-95 {
			living, priv = "living", "restricted"
		}

		scope := "inlaw"
		if directSet[s] {
			scope = "direct"
		} else if directSet[fatherOf[s]] || directSet[motherOf[s]] {
			scope = "blood_sibling"
		} else {
			for _, sb := range siblingsOf[s] {
				if directSet[sb] {
					scope = "blood_sibling"
					break
				}
			}
		}

		rels := &RelationsInfo{}
		hasRels := false
		if f := fatherOf[s]; f != "" {
			rels.Father = &RelRef{ID: f}
			hasRels = true
		}
		if m := motherOf[s]; m != "" {
			rels.Mother = &RelRef{ID: m}
			hasRels = true
		}
		if len(spousesOf[s]) > 0 {
			sort.Strings(spousesOf[s])
			for _, x := range spousesOf[s] {
				rels.Spouses = append(rels.Spouses, RelRef{ID: x})
			}
			hasRels = true
		}
		if len(childrenOf[s]) > 0 {
			sort.Strings(childrenOf[s])
			for _, x := range childrenOf[s] {
				rels.Children = append(rels.Children, RelRef{ID: x})
			}
			hasRels = true
		}
		if len(siblingsOf[s]) > 0 {
			sort.Strings(siblingsOf[s])
			for _, x := range siblingsOf[s] {
				rels.Siblings = append(rels.Siblings, RelRef{ID: x})
			}
			hasRels = true
		}
		if !hasRels {
			rels = nil
		}

		var docs []DocEntry
		seenS := map[string]bool{}
		for i, sr := range rec.sours {
			if seenS[sr] || sours[sr] == nil {
				continue
			}
			seenS[sr] = true
			so := sours[sr]
			did := reNonAlnum.ReplaceAllString(sr, "")
			if did == "" {
				did = fmt.Sprintf("S-%d", i+1)
			}
			doc := DocEntry{
				ID:              did,
				Title:           so.titl,
				Type:            "archive_dossier",
				ArchiveRef:      so.publ,
				Summary:         so.note,
				Redistributable: false,
			}
			if doc.Title == "" {
				doc.Title = "Источник " + did
			}
			if u := reHTTPURL.FindString(so.note); u != "" {
				doc.URL = strings.TrimRight(u, ".,;)")
			}
			docs = append(docs, doc)
		}

		var genPtr *int
		if g := genOf[s]; g > 0 {
			genPtr = &g
		}
		p := Person{
			ID:      s,
			Name:    nm,
			Sex:     rec.sex,
			Living:  living,
			Privacy: priv,
			Bloodline: BloodlineInfo{
				Scope:      scope,
				Branch:     branchOf[s],
				Generation: genPtr,
			},
			Status:     "confirmed",
			Birth:      rec.birth,
			Death:      rec.death,
			Occupation: strings.Join(rec.occu, "; "),
			Relations:  rels,
			Docs:       docs,
			Notes:      strings.Join(rec.notes, "\n"),
		}

		surFolder := Slugify(nm.Surname, branchOf[s])
		pdir := filepath.Join(peopleRoot, surFolder, s)
		if err := os.MkdirAll(pdir, 0o755); err != nil {
			return ImportResult{}, err
		}
		outBytes, err := yaml.Marshal(&p)
		if err != nil {
			return ImportResult{}, err
		}
		if err := os.WriteFile(filepath.Join(pdir, "data.yaml"), outBytes, 0o644); err != nil {
			return ImportResult{}, err
		}
	}

	probandNm := parsedNames[slugToXref[probandSlug]]
	probandSur := probandNm.Surname
	if probandSur == "" {
		probandSur = strings.Fields(probandNm.Full)[0]
	}
	if title == "" {
		title = "Древо семьи " + probandSur
	}
	hide := true
	secFocus := "Фокус по роду"
	cfg := ArchiveConfig{
		ArchiveVersion:    "2.1",
		Title:             title,
		Subtitle:          "Импортировано из " + filepath.Base(gedPath),
		Bio:               fmt.Sprintf("Архив построен вокруг %s. Проверьте ветки, добавьте координаты мест и архивные источники.", probandNm.Full),
		Proband:           probandSlug,
		SearchPlaceholder: probandSur + ", год, место...",
		Privacy: PrivacyConfig{
			LivingCutoffYears:                DefaultLivingCutoffYears,
			PublicHideNonRedistributableScan: &hide,
		},
		Branches: branchCfg,
		Groups: []GroupConfig{
			{Section: nil, ID: "all", Title: "Все персоны архива", Sub: "Полный архив: кровный род ({blood}) + свойственники ({nonblood})"},
			{Section: &secFocus, ID: "direct", Title: "Только прямые предки", Sub: "{direct} прямых предков"},
			{Section: &secFocus, ID: "confirmed", Title: "Подтверждённые персоны", Sub: "Все подтверждённые карточки"},
			{Section: &secFocus, ID: "candidates", Title: "Кандидаты и гипотезы", Sub: "Зацепки на проверку"},
		},
		Letters: []LetterConfig{},
	}
	cfgBytes, err := yaml.Marshal(&cfg)
	if err != nil {
		return ImportResult{}, err
	}
	if err := os.WriteFile(filepath.Join(root, "archive.yaml"), cfgBytes, 0o644); err != nil {
		return ImportResult{}, err
	}

	if clearDemo {
		unclDir := filepath.Join(root, "unclassified")
		_ = os.RemoveAll(unclDir)
		_ = os.MkdirAll(unclDir, 0o755)
		_ = os.WriteFile(filepath.Join(unclDir, "index.yaml"), []byte("docs: []\n"), 0o644)
	}

	return ImportResult{Written: len(allSlugs), ProbandSlug: probandSlug, Branches: branchOrder}, nil
}

func atoi(s string) int {
	n, _ := strconv.Atoi(s)
	return n
}

func normalizeSearch(s string) string {
	return strings.ReplaceAll(strings.ToLower(s), "ё", "е")
}
