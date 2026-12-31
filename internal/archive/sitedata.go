package archive

import (
	"fmt"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

type SiteOptions struct {
	BloodlineOnly bool
	PublicOnly    bool
	URLPrefix     string // "" for offline site/index.html ("../"), "/files/" for HTTP server mode
	GedcomURL     string // "../family.ged" for offline, "/family.ged" for HTTP server mode
	CurrentYear   int
}

var scopeToKinship = map[string]string{
	"direct":          "direct",
	"blood_sibling":   "sibling",
	"blood_candidate": "ancestor_hyp",
	"inlaw":           "inlaw",
	"godparent":       "godparent",
}

func isImageExt(p string) bool {
	switch strings.ToLower(filepath.Ext(p)) {
	case ".jpg", ".jpeg", ".png", ".webp", ".gif", ".bmp", ".tif", ".tiff":
		return true
	default:
		return false
	}
}

func inferTreeParents(selected map[string]*Person, probandID string) map[string]string {
	if len(selected) == 0 {
		return map[string]string{}
	}
	rootID := probandID
	if _, ok := selected[rootID]; !ok {
		rootID = sortedPersonIDs(selected)[0]
	}

	explicit := map[string]string{}
	for pid, p := range selected {
		if pid == rootID {
			explicit[pid] = ""
			continue
		}
		if p.Site != nil && p.Site.TreeParent != "" && p.Site.TreeParent != pid {
			if _, ok := selected[p.Site.TreeParent]; ok {
				explicit[pid] = p.Site.TreeParent
			}
		}
	}

	parentsMap := map[string][]string{}
	childrenMap := map[string][]string{}
	siblingsMap := map[string][]string{}
	spousesMap := map[string][]string{}
	addUniq := func(m map[string][]string, k, v string) {
		for _, ex := range m[k] {
			if ex == v {
				return
			}
		}
		m[k] = append(m[k], v)
	}

	for _, pid := range sortedPersonIDs(selected) {
		p := selected[pid]
		if p.Relations == nil {
			continue
		}
		for _, ref := range []*RelRef{p.Relations.Father, p.Relations.Mother} {
			if ref != nil && ref.ID != "" {
				if _, ok := selected[ref.ID]; ok {
					addUniq(parentsMap, pid, ref.ID)
					addUniq(childrenMap, ref.ID, pid)
				}
			}
		}
		for _, ch := range p.Relations.Children {
			if _, ok := selected[ch.ID]; ok {
				addUniq(childrenMap, pid, ch.ID)
				addUniq(parentsMap, ch.ID, pid)
			}
		}
		for _, sb := range p.Relations.Siblings {
			if sb.ID != pid {
				if _, ok := selected[sb.ID]; ok {
					addUniq(siblingsMap, pid, sb.ID)
					addUniq(siblingsMap, sb.ID, pid)
				}
			}
		}
		for _, sp := range p.Relations.Spouses {
			if sp.ID != pid {
				if _, ok := selected[sp.ID]; ok {
					addUniq(spousesMap, pid, sp.ID)
					addUniq(spousesMap, sp.ID, pid)
				}
			}
		}
	}

	computed := map[string]string{rootID: ""}
	queue := []string{rootID}

	// Respect explicit tree_parent links anchored to root
	for {
		changed := false
		for _, pid := range sortedPersonIDs(selected) {
			tp, hasExp := explicit[pid]
			if !hasExp {
				continue
			}
			if _, done := computed[pid]; done {
				continue
			}
			if _, parentDone := computed[tp]; parentDone {
				computed[pid] = tp
				queue = append(queue, pid)
				changed = true
			}
		}
		if !changed {
			break
		}
	}

	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]
		neighbors := make([]string, 0, len(parentsMap[cur])+len(siblingsMap[cur])+len(childrenMap[cur])+len(spousesMap[cur]))
		neighbors = append(neighbors, parentsMap[cur]...)
		neighbors = append(neighbors, siblingsMap[cur]...)
		neighbors = append(neighbors, childrenMap[cur]...)
		neighbors = append(neighbors, spousesMap[cur]...)
		for _, nxt := range neighbors {
			if _, done := computed[nxt]; !done {
				computed[nxt] = cur
				queue = append(queue, nxt)
			}
		}
	}

	for _, pid := range sortedPersonIDs(selected) {
		if _, done := computed[pid]; !done {
			computed[pid] = rootID
		}
	}
	return computed
}

// BuildSiteData transforms a validated Archive into the JSON payload consumed by the SolidJS UI.
func BuildSiteData(a *Archive, opts SiteOptions) SiteData {
	curYear := opts.CurrentYear
	if curYear == 0 {
		curYear = time.Now().Year()
	}
	cutoff := a.Config.Privacy.CutoffYears()
	hideNonRedist := a.Config.Privacy.HideNonRedistributable()
	urlPrefix := opts.URLPrefix
	if urlPrefix == "" {
		urlPrefix = "../"
	}
	gedcomURL := opts.GedcomURL
	if gedcomURL == "" {
		gedcomURL = "../family.ged"
	}

	selected := map[string]*Person{}
	for pid, p := range a.People {
		if opts.BloodlineOnly && (p.Bloodline.Scope == "inlaw" || p.Bloodline.Scope == "godparent") {
			continue
		}
		selected[pid] = p
	}

	probandID := a.Config.Proband
	if _, ok := selected[probandID]; !ok && len(selected) > 0 {
		probandID = sortedPersonIDs(selected)[0]
	}

	treeParents := inferTreeParents(selected, probandID)
	personsOut := make([]SitePerson, 0, len(selected))
	recordsOut := make([]SiteRecord, 0)
	seenRec := map[string]bool{}

	for _, pid := range sortedPersonIDs(selected) {
		p := selected[pid]
		relDir := a.PersonDirs[pid]
		absDir := filepath.Join(a.Root, filepath.FromSlash(relDir))

		kinship, ok := scopeToKinship[p.Bloodline.Scope]
		if !ok {
			kinship = "ancestor_hyp"
		}
		isPriv := opts.PublicOnly && (p.Privacy == "restricted" || p.Privacy == "family_only" || IsPresumedLiving(p, curYear, cutoff))

		var portraitOut *string
		if p.Portrait != "" && !isPriv {
			pAbs := filepath.Clean(filepath.Join(absDir, p.Portrait))
			if fileExists(pAbs) {
				rel, _ := filepath.Rel(a.Root, pAbs)
				u := urlPrefix + filepath.ToSlash(rel)
				portraitOut = &u
			}
		}

		artsOut := make([]SiteArtifact, 0, len(p.Docs))
		for _, doc := range p.Docs {
			var imgOut *string
			scanHidden := false
			urlOut := doc.URL
			if urlOut != "" && !strings.HasPrefix(urlOut, "http://") && !strings.HasPrefix(urlOut, "https://") {
				uAbs := filepath.Clean(filepath.Join(absDir, urlOut))
				if fileExists(uAbs) {
					rel, _ := filepath.Rel(a.Root, uAbs)
					urlOut = urlPrefix + filepath.ToSlash(rel)
				} else {
					urlOut = ""
				}
			}

			relFromRoot := ""
			if doc.File != "" {
				fAbs := filepath.Clean(filepath.Join(absDir, doc.File))
				if rel, err := filepath.Rel(a.Root, fAbs); err == nil {
					relFromRoot = filepath.ToSlash(rel)
				}
			} else if doc.Ref != "" {
				fAbs := filepath.Clean(filepath.Join(absDir, doc.Ref))
				if rel, err := filepath.Rel(a.Root, fAbs); err == nil {
					relFromRoot = filepath.ToSlash(rel)
				}
			}

			canShowScan := !isPriv && (!opts.PublicOnly || !hideNonRedist || doc.Redistributable)

			if relFromRoot != "" && fileExists(filepath.Join(a.Root, filepath.FromSlash(relFromRoot))) {
				isImg := isImageExt(relFromRoot)
				if isImg {
					if canShowScan {
						u := urlPrefix + relFromRoot
						imgOut = &u
						if urlOut == "" {
							urlOut = u
						}
					} else {
						scanHidden = true
						if urlOut != "" && !strings.HasPrefix(urlOut, "http://") && !strings.HasPrefix(urlOut, "https://") {
							urlOut = ""
						}
					}
				} else if canShowScan && urlOut == "" {
					urlOut = urlPrefix + relFromRoot
				}

				inGallery := doc.Gallery != nil && *doc.Gallery
				if isImg && doc.File != "" && inGallery && canShowScan && !seenRec[relFromRoot] {
					seenRec[relFromRoot] = true
					cat := doc.GalleryCategory
					if cat == "" {
						cat = "archive"
					}
					u := urlPrefix + relFromRoot
					recordsOut = append(recordsOut, SiteRecord{
						ID:      doc.ID,
						Title:   doc.Title,
						Ref:     doc.ArchiveRef,
						Date:    doc.Date,
						Summary: doc.Summary,
						Img:     u,
						Thumb:   u,
						Cat:     cat,
					})
				}
			}

			idVal := doc.ID
			if idVal == "" {
				idVal = "DOC"
			}
			titleVal := doc.Title
			if titleVal == "" {
				titleVal = "Документ"
			}
			artsOut = append(artsOut, SiteArtifact{
				ID:         idVal,
				Title:      titleVal,
				Ref:        doc.ArchiveRef,
				Date:       doc.Date,
				Img:        imgOut,
				URL:        urlOut,
				ScanHidden: scanHidden,
			})
		}

		// Lifespan label
		lifespan := p.LifespanLabel
		if lifespan == "" && !isPriv {
			var by, dy *int
			if p.Birth != nil {
				by = p.Birth.Year
			}
			if p.Death != nil {
				dy = p.Death.Year
			}
			if by != nil && dy != nil {
				lifespan = fmt.Sprintf("%d–%d", *by, *dy)
			} else if by != nil {
				lifespan = fmt.Sprintf("род. %d", *by)
			}
		}

		// Groups
		groups := []string{"all"}
		addGroup := func(g string) {
			for _, ex := range groups {
				if ex == g {
					return
				}
			}
			groups = append(groups, g)
		}
		if p.Site != nil {
			for _, g := range p.Site.Groups {
				addGroup(g)
			}
		}
		if p.Bloodline.Scope == "direct" {
			addGroup("direct")
		}
		if p.Status == "confirmed" {
			addGroup("confirmed")
		}
		if p.Status == "candidate" || p.Status == "hypothesis" {
			addGroup("candidates")
		}

		var sibMode *string
		if p.Site != nil && p.Site.SibMode != "" {
			s := p.Site.SibMode
			sibMode = &s
		} else if kinship == "sibling" {
			s := "sameRing"
			sibMode = &s
		}

		var island *string
		if p.Site != nil && p.Site.Island != "" {
			isl := p.Site.Island
			island = &isl
		}

		var tpPtr *string
		if tp := treeParents[pid]; tp != "" {
			tpCopy := tp
			tpPtr = &tpCopy
		}

		shortName := p.Name.Short
		if shortName == "" {
			shortName = p.Name.Full
		}
		origName := strings.Join(p.Name.AsWritten, "; ")
		if origName == "" {
			origName = p.Name.Full
		}

		var birthY, deathY, endY *int
		var birthTxt, deathTxt, place, placesFull string
		var lat, lon *float64
		if !isPriv {
			if p.Birth != nil {
				birthY = p.Birth.Year
				birthTxt = p.Birth.Date
				if birthTxt == "" && p.Birth.Year != nil {
					birthTxt = strconv.Itoa(*p.Birth.Year)
				}
				place = p.Birth.Place
				placesFull = p.Birth.PlacesFull
				if placesFull == "" {
					placesFull = place
				}
				lat = p.Birth.Lat
				lon = p.Birth.Lon
			}
			if p.Death != nil {
				deathY = p.Death.Year
				deathTxt = p.Death.Date
				if deathTxt == "" && p.Death.Year != nil {
					deathTxt = strconv.Itoa(*p.Death.Year)
				}
				if p.Death.EndYear != nil {
					endY = p.Death.EndYear
				} else if p.Death.Year != nil {
					endY = p.Death.Year
				}
			}
			if endY == nil && p.Living == "living" {
				y := curYear
				endY = &y
			}
		}

		treeDashed := p.Status != "confirmed"
		if p.Site != nil && p.Site.TreeDashed {
			treeDashed = true
		}

		sex := p.Sex
		if sex == "" {
			sex = "U"
		}

		var relSummary, notes, occ string
		if !isPriv {
			if p.Relations != nil {
				relSummary = p.Relations.Summary
			}
			notes = p.Notes
			occ = p.Occupation
		} else {
			lifespan = ""
			artsOut = []SiteArtifact{}
		}

		personsOut = append(personsOut, SitePerson{
			ID:         pid,
			Sex:        sex,
			Name:       shortName,
			FullLabel:  p.Name.Full,
			OrigName:   origName,
			Branch:     p.Bloodline.Branch,
			Direct:     p.Bloodline.Scope == "direct",
			Living:     p.Living,
			Confirmed:  p.Status == "confirmed",
			Birth:      birthY,
			Death:      deathY,
			End:        endY,
			Lifespan:   lifespan,
			BirthText:  birthTxt,
			DeathText:  deathTxt,
			Place:      place,
			PlacesFull: placesFull,
			Lat:        lat,
			Lon:        lon,
			Occupation: occ,
			Relatives:  relSummary,
			Notes:      notes,
			Portrait:   portraitOut,
			Artifacts:  artsOut,
			Groups:     groups,
			TreeParent: tpPtr,
			TreeDashed: treeDashed,
			Kinship:    kinship,
			SibMode:    sibMode,
			Island:     island,
			RelLabel:   p.Bloodline.Relation,
		})
	}

	// Reclassify candidates hanging off a sibling into sibling collateral branch
	byID := make(map[string]*SitePerson, len(personsOut))
	for i := range personsOut {
		byID[personsOut[i].ID] = &personsOut[i]
	}
	for i := range personsOut {
		if personsOut[i].Kinship != "ancestor_hyp" {
			continue
		}
		var par *SitePerson
		if personsOut[i].TreeParent != nil {
			par = byID[*personsOut[i].TreeParent]
		}
		for par != nil && par.Kinship == "ancestor_hyp" {
			if par.TreeParent == nil {
				par = nil
				break
			}
			par = byID[*par.TreeParent]
		}
		if par != nil && par.Kinship == "sibling" {
			personsOut[i].Kinship = "sibling"
		}
	}

	// Unclassified gallery records
	for _, item := range a.Unclassified.Docs {
		inGallery := item.Gallery == nil || *item.Gallery
		if !inGallery || item.File == "" {
			continue
		}
		if opts.PublicOnly && hideNonRedist && !item.Redistributable {
			continue
		}
		rel := "unclassified/" + item.File
		if seenRec[rel] || !isImageExt(rel) || !fileExists(filepath.Join(a.Root, filepath.FromSlash(rel))) {
			continue
		}
		seenRec[rel] = true
		cat := item.GalleryCategory
		if cat == "" {
			cat = "archive"
		}
		u := urlPrefix + rel
		recordsOut = append(recordsOut, SiteRecord{
			ID:      item.ID,
			Title:   item.Title,
			Ref:     item.ArchiveRef,
			Date:    item.Date,
			Summary: item.Summary,
			Img:     u,
			Thumb:   u,
			Cat:     cat,
		})
	}

	sort.Slice(recordsOut, func(i, j int) bool {
		if recordsOut[i].ID != recordsOut[j].ID {
			return recordsOut[i].ID < recordsOut[j].ID
		}
		return recordsOut[i].Img < recordsOut[j].Img
	})

	// Relations
	relsOut := make([]SiteRelation, 0)
	seenRel := map[string]bool{}
	addRel := func(aID, bID, typ, st string) {
		if st == "" {
			st = "single-source"
		}
		if typ != "parent-of" && aID > bID {
			aID, bID = bID, aID
		}
		key := aID + "|" + bID + "|" + typ
		if seenRel[key] {
			return
		}
		seenRel[key] = true
		relsOut = append(relsOut, SiteRelation{A: aID, B: bID, Type: typ, Status: st})
	}

	for _, pid := range sortedPersonIDs(selected) {
		p := selected[pid]
		if p.Relations == nil {
			continue
		}
		for _, ref := range []*RelRef{p.Relations.Father, p.Relations.Mother} {
			if ref != nil && ref.ID != "" {
				if _, ok := selected[ref.ID]; ok {
					addRel(ref.ID, pid, "parent-of", ref.Status)
				}
			}
		}
		for _, ch := range p.Relations.Children {
			if _, ok := selected[ch.ID]; ok {
				addRel(pid, ch.ID, "parent-of", ch.Status)
			}
		}
		for _, sp := range p.Relations.Spouses {
			if _, ok := selected[sp.ID]; ok {
				addRel(pid, sp.ID, "spouse-of", sp.Status)
			}
		}
		for _, sb := range p.Relations.Siblings {
			if _, ok := selected[sb.ID]; ok {
				addRel(pid, sb.ID, "sibling-of", sb.Status)
			}
		}
	}

	directCnt, nonBloodCnt := 0, 0
	minYear, maxYear := 9999, curYear
	hasYear := false
	for _, p := range personsOut {
		if p.Direct {
			directCnt++
		}
		if p.Kinship == "inlaw" || p.Kinship == "godparent" {
			nonBloodCnt++
		}
		for _, yp := range []*int{p.Birth, p.Death, p.End} {
			if yp != nil {
				hasYear = true
				if *yp < minYear {
					minYear = *yp
				}
				if *yp > maxYear {
					maxYear = *yp
				}
			}
		}
	}
	if !hasYear {
		minYear = curYear - 100
	}
	bloodCnt := len(personsOut) - nonBloodCnt

	var maxGen *int
	for _, p := range selected {
		if p.Bloodline.Generation != nil {
			if maxGen == nil || *p.Bloodline.Generation > *maxGen {
				v := *p.Bloodline.Generation
				maxGen = &v
			}
		}
	}

	groupsOut := make([]GroupConfig, 0, len(a.Config.Groups))
	repl := strings.NewReplacer(
		"{direct}", strconv.Itoa(directCnt),
		"{blood}", strconv.Itoa(bloodCnt),
		"{nonblood}", strconv.Itoa(nonBloodCnt),
	)
	for _, g := range a.Config.Groups {
		g.Sub = repl.Replace(g.Sub)
		groupsOut = append(groupsOut, g)
	}

	lettersOut := make([]LetterConfig, 0, len(a.Config.Letters))
	for _, l := range a.Config.Letters {
		href := l.Href
		if strings.HasPrefix(href, "http://") || strings.HasPrefix(href, "https://") {
			lettersOut = append(lettersOut, l)
			continue
		}
		// Resolve relative to site/
		target := filepath.Clean(filepath.Join(a.Root, "site", href))
		if fileExists(target) {
			rel, _ := filepath.Rel(a.Root, target)
			l.Href = urlPrefix + filepath.ToSlash(rel)
			lettersOut = append(lettersOut, l)
		}
	}

	branchOrder := a.Config.BranchOrder
	if len(branchOrder) == 0 {
		for k := range a.Config.Branches {
			branchOrder = append(branchOrder, k)
		}
		sort.Strings(branchOrder)
	}

	title := a.Config.Title
	if title == "" {
		title = "Семейный архив"
	}
	probandName := title
	if pp, ok := selected[probandID]; ok {
		if pp.Name.Short != "" {
			probandName = pp.Name.Short
		} else {
			probandName = pp.Name.Full
		}
	}
	searchPH := a.Config.SearchPlaceholder
	if searchPH == "" {
		searchPH = "Поиск по ФИО, месту, году или архиву..."
	}

	return SiteData{
		Meta: SiteMeta{
			Title:             title,
			Subtitle:          a.Config.Subtitle,
			Bio:               a.Config.Bio,
			Proband:           probandID,
			ProbandName:       probandName,
			SearchPlaceholder: searchPH,
			MinYear:           minYear,
			MaxYear:           maxYear,
			MaxGen:            maxGen,
			PublicMode:        opts.PublicOnly,
		},
		Counts: SiteCounts{
			Direct:   directCnt,
			Blood:    bloodCnt,
			NonBlood: nonBloodCnt,
			Total:    len(personsOut),
			Records:  len(recordsOut),
		},
		BranchOrder: branchOrder,
		Branches:    a.Config.Branches,
		Groups:      groupsOut,
		Persons:     personsOut,
		Rels:        relsOut,
		Records:     recordsOut,
		Letters:     lettersOut,
		GedcomURL:   gedcomURL,
	}
}
