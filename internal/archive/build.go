package archive

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

type BuildResult struct {
	Counts   SiteCounts
	GedIndis int
	GedFams  int
	HTMLPath string
	GedPath  string
}

// BuildOffline compiles standalone site/index.html (from embedded SolidJS single-file bundle) and family.ged.
func BuildOffline(a *Archive, uiHTML []byte, publicOnly, bloodlineOnly, gedcomOnly bool) (BuildResult, error) {
	var res BuildResult
	gedText, nIndi, nFam := ExportGEDCOM(a, publicOnly, bloodlineOnly)
	gedPath := filepath.Join(a.Root, "family.ged")
	if err := os.WriteFile(gedPath, []byte(gedText), 0o644); err != nil {
		return res, fmt.Errorf("write family.ged: %w", err)
	}
	res.GedIndis = nIndi
	res.GedFams = nFam
	res.GedPath = gedPath

	if gedcomOnly || len(uiHTML) == 0 {
		return res, nil
	}

	siteData := BuildSiteData(a, SiteOptions{
		BloodlineOnly: bloodlineOnly,
		PublicOnly:    publicOnly,
		URLPrefix:     "../",
		GedcomURL:     "../family.ged",
	})
	res.Counts = siteData.Counts

	payload, err := json.Marshal(siteData)
	if err != nil {
		return res, fmt.Errorf("marshal site data: %w", err)
	}
	safeJSON := strings.ReplaceAll(string(payload), "</", "<\\/")
	inject := fmt.Sprintf("<script>window.__DREVO_DATA__ = %s;</script>\n</head>", safeJSON)

	htmlStr := string(uiHTML)
	if !strings.Contains(htmlStr, "</head>") {
		return res, fmt.Errorf("embedded UI HTML missing </head> tag")
	}
	outHTML := strings.Replace(htmlStr, "</head>", inject, 1)

	siteDir := filepath.Join(a.Root, "site")
	if err := os.MkdirAll(siteDir, 0o755); err != nil {
		return res, err
	}
	htmlPath := filepath.Join(siteDir, "index.html")
	if err := os.WriteFile(htmlPath, []byte(outHTML), 0o644); err != nil {
		return res, err
	}
	res.HTMLPath = htmlPath
	return res, nil
}
