package archive

import (
	"gopkg.in/yaml.v3"
)

const DefaultLivingCutoffYears = 110

// RelRef handles YAML relations that may be either a bare string slug or an object {id, status}.
type RelRef struct {
	ID     string `yaml:"id" json:"id"`
	Status string `yaml:"status,omitempty" json:"status,omitempty"`
}

func (r *RelRef) UnmarshalYAML(value *yaml.Node) error {
	if value.Kind == yaml.ScalarNode {
		var s string
		if err := value.Decode(&s); err != nil {
			return err
		}
		r.ID = s
		return nil
	}
	type rawRel struct {
		ID     string `yaml:"id"`
		Status string `yaml:"status"`
	}
	var rr rawRel
	if err := value.Decode(&rr); err != nil {
		return err
	}
	r.ID = rr.ID
	r.Status = rr.Status
	return nil
}

func (r RelRef) MarshalYAML() (any, error) {
	if r.Status == "" {
		return r.ID, nil
	}
	type rawRel struct {
		ID     string `yaml:"id"`
		Status string `yaml:"status,omitempty"`
	}
	return rawRel{ID: r.ID, Status: r.Status}, nil
}

type ArchiveConfig struct {
	ArchiveVersion    string                  `yaml:"archive_version"`
	Title             string                  `yaml:"title"`
	Subtitle          string                  `yaml:"subtitle,omitempty"`
	Bio               string                  `yaml:"bio,omitempty"`
	Proband           string                  `yaml:"proband"`
	SearchPlaceholder string                  `yaml:"search_placeholder,omitempty"`
	Privacy           PrivacyConfig           `yaml:"privacy,omitempty"`
	Branches          map[string]BranchConfig `yaml:"branches"`
	BranchOrder       []string                `yaml:"-"` // Preserves YAML declaration order
	Groups            []GroupConfig           `yaml:"groups"`
	Letters           []LetterConfig          `yaml:"letters,omitempty"`
}

type PrivacyConfig struct {
	LivingCutoffYears                int   `yaml:"living_cutoff_years,omitempty"`
	PublicHideNonRedistributableScan *bool `yaml:"public_hide_non_redistributable_scans,omitempty"`
}

func (p PrivacyConfig) CutoffYears() int {
	if p.LivingCutoffYears > 0 {
		return p.LivingCutoffYears
	}
	return DefaultLivingCutoffYears
}

func (p PrivacyConfig) HideNonRedistributable() bool {
	if p.PublicHideNonRedistributableScan == nil {
		return true
	}
	return *p.PublicHideNonRedistributableScan
}

type BranchConfig struct {
	Name  string `yaml:"name" json:"name"`
	Sub   string `yaml:"sub" json:"sub"`
	Color string `yaml:"color" json:"color"`
}

type GroupConfig struct {
	Section *string `yaml:"section" json:"section"`
	ID      string  `yaml:"id" json:"id"`
	Title   string  `yaml:"title" json:"title"`
	Sub     string  `yaml:"sub" json:"sub"`
}

type LetterConfig struct {
	Title string `yaml:"title" json:"title"`
	Desc  string `yaml:"desc" json:"desc"`
	Href  string `yaml:"href" json:"href"`
}

type Schema struct {
	SchemaVersion string `yaml:"schema_version"`
	Conventions   struct {
		PersonFolderPattern string `yaml:"person_folder_pattern"`
	} `yaml:"conventions"`
	Enums struct {
		Sex            []string `yaml:"sex"`
		Living         []string `yaml:"living"`
		Privacy        []string `yaml:"privacy"`
		BloodlineScope []string `yaml:"bloodline_scope"`
		Status         []string `yaml:"status"`
		Confidence     []string `yaml:"confidence"`
		Calendar       []string `yaml:"calendar"`
		DatePrecision  []string `yaml:"date_precision"`
		DocType        []string `yaml:"doc_type"`
		GalleryCat     []string `yaml:"gallery_category"`
	} `yaml:"enums"`
	PersonSchema struct {
		Required []string `yaml:"required"`
	} `yaml:"person_schema"`
}

type Person struct {
	ID            string         `yaml:"id"`
	Name          PersonName     `yaml:"name"`
	Sex           string         `yaml:"sex"`
	Living        string         `yaml:"living"`
	Privacy       string         `yaml:"privacy,omitempty"`
	Bloodline     BloodlineInfo  `yaml:"bloodline"`
	Status        string         `yaml:"status"`
	Confidence    string         `yaml:"confidence,omitempty"`
	Portrait      string         `yaml:"portrait,omitempty"`
	Birth         *EventInfo     `yaml:"birth,omitempty"`
	Death         *EventInfo     `yaml:"death,omitempty"`
	LifespanLabel string         `yaml:"lifespan_label,omitempty"`
	Occupation    string         `yaml:"occupation,omitempty"`
	Confession    string         `yaml:"confession,omitempty"`
	Relations     *RelationsInfo `yaml:"relations,omitempty"`
	Docs          []DocEntry     `yaml:"docs,omitempty"`
	Claims        []ClaimEntry   `yaml:"claims,omitempty"`
	Site          *SiteHints     `yaml:"site,omitempty"`
	Notes         string         `yaml:"notes,omitempty"`
}

type PersonName struct {
	Full          string   `yaml:"full"`
	Short         string   `yaml:"short,omitempty"`
	Surname       string   `yaml:"surname,omitempty"`
	MaidenSurname string   `yaml:"maiden_surname,omitempty"`
	Given         string   `yaml:"given,omitempty"`
	Patronymic    string   `yaml:"patronymic,omitempty"`
	AsWritten     []string `yaml:"as_written,omitempty"`
	Variants      []string `yaml:"variants,omitempty"`
}

type BloodlineInfo struct {
	Scope      string `yaml:"scope"`
	Branch     string `yaml:"branch"`
	Generation *int   `yaml:"generation,omitempty"`
	Relation   string `yaml:"relation,omitempty"`
}

type EventInfo struct {
	Year         *int     `yaml:"year,omitempty"`
	EndYear      *int     `yaml:"end_year,omitempty"`
	Date         string   `yaml:"date,omitempty"`
	Calendar     string   `yaml:"calendar,omitempty"`
	Precision    string   `yaml:"precision,omitempty"`
	Place        string   `yaml:"place,omitempty"`
	PlacesFull   string   `yaml:"places_full,omitempty"`
	Jurisdiction string   `yaml:"jurisdiction,omitempty"`
	Lat          *float64 `yaml:"lat,omitempty"`
	Lon          *float64 `yaml:"lon,omitempty"`
}

type RelationsInfo struct {
	Father   *RelRef  `yaml:"father,omitempty"`
	Mother   *RelRef  `yaml:"mother,omitempty"`
	Spouses  []RelRef `yaml:"spouses,omitempty"`
	Children []RelRef `yaml:"children,omitempty"`
	Siblings []RelRef `yaml:"siblings,omitempty"`
	Summary  string   `yaml:"summary,omitempty"`
}

type DocEntry struct {
	ID              string         `yaml:"id"`
	Title           string         `yaml:"title"`
	Type            string         `yaml:"type"`
	Date            string         `yaml:"date,omitempty"`
	File            string         `yaml:"file,omitempty"`
	Ref             string         `yaml:"ref,omitempty"`
	URL             string         `yaml:"url,omitempty"`
	ArchiveRef      string         `yaml:"archive_ref,omitempty"`
	SHA256          string         `yaml:"sha256,omitempty"`
	Summary         string         `yaml:"summary,omitempty"`
	Gallery         *bool          `yaml:"gallery,omitempty"`
	GalleryCategory string         `yaml:"gallery_category,omitempty"`
	Redistributable bool           `yaml:"redistributable,omitempty"`
	ExportOmitted   map[string]any `yaml:"export_omitted,omitempty"`
}

type ClaimEntry struct {
	ID      string   `yaml:"id"`
	Type    string   `yaml:"type,omitempty"`
	Sources []string `yaml:"sources,omitempty"`
	Summary string   `yaml:"summary,omitempty"`
}

type SiteHints struct {
	Groups     []string `yaml:"groups,omitempty"`
	TreeParent string   `yaml:"tree_parent,omitempty"`
	TreeDashed bool     `yaml:"tree_dashed,omitempty"`
	SibMode    string   `yaml:"sib_mode,omitempty"`
	Island     string   `yaml:"island,omitempty"`
}

type UnclassifiedIndex struct {
	Docs []UnclassifiedDoc `yaml:"docs"`
}

type UnclassifiedDoc struct {
	ID              string         `yaml:"id"`
	Title           string         `yaml:"title"`
	File            string         `yaml:"file,omitempty"`
	Type            string         `yaml:"type,omitempty"`
	Date            string         `yaml:"date,omitempty"`
	ArchiveRef      string         `yaml:"archive_ref,omitempty"`
	URL             string         `yaml:"url,omitempty"`
	SHA256          string         `yaml:"sha256,omitempty"`
	Summary         string         `yaml:"summary,omitempty"`
	RelatedBranches []string       `yaml:"related_branches,omitempty"`
	PossiblePeople  []string       `yaml:"possible_people,omitempty"`
	Gallery         *bool          `yaml:"gallery,omitempty"`
	GalleryCategory string         `yaml:"gallery_category,omitempty"`
	Redistributable bool           `yaml:"redistributable,omitempty"`
	Status          string         `yaml:"status,omitempty"`
	ExportOmitted   map[string]any `yaml:"export_omitted,omitempty"`
}

// Archive is the fully loaded repository state.
type Archive struct {
	Root         string
	Schema       Schema
	Config       ArchiveConfig
	People       map[string]*Person
	PersonDirs   map[string]string // id -> relative path (e.g. "people/sokolov/sokolov-ivan-1914")
	Unclassified UnclassifiedIndex
}

// --- JSON SiteData contract consumed by SolidJS frontend ---

type SiteMeta struct {
	Title             string `json:"title"`
	Subtitle          string `json:"subtitle"`
	Bio               string `json:"bio"`
	Proband           string `json:"proband"`
	ProbandName       string `json:"probandName"`
	SearchPlaceholder string `json:"searchPlaceholder"`
	MinYear           int    `json:"minYear"`
	MaxYear           int    `json:"maxYear"`
	MaxGen            *int   `json:"maxGen"`
	PublicMode        bool   `json:"publicMode"`
}

type SiteCounts struct {
	Direct   int `json:"direct"`
	Blood    int `json:"blood"`
	NonBlood int `json:"nonblood"`
	Total    int `json:"total"`
	Records  int `json:"records"`
}

type SiteArtifact struct {
	ID         string  `json:"id"`
	Title      string  `json:"title"`
	Ref        string  `json:"ref"`
	Date       string  `json:"date"`
	Img        *string `json:"img"`
	URL        string  `json:"url"`
	ScanHidden bool    `json:"scan_hidden"`
}

type SitePerson struct {
	ID         string         `json:"id"`
	Sex        string         `json:"sex"`
	Name       string         `json:"name"`
	FullLabel  string         `json:"full_label"`
	OrigName   string         `json:"orig_name"`
	Branch     string         `json:"branch"`
	Direct     bool           `json:"direct"`
	Living     string         `json:"living"`
	Confirmed  bool           `json:"confirmed"`
	Birth      *int           `json:"birth"`
	Death      *int           `json:"death"`
	End        *int           `json:"end"`
	Lifespan   string         `json:"lifespan"`
	BirthText  string         `json:"birth_text"`
	DeathText  string         `json:"death_text"`
	Place      string         `json:"place"`
	PlacesFull string         `json:"places_full"`
	Lat        *float64       `json:"lat"`
	Lon        *float64       `json:"lon"`
	Occupation string         `json:"occupation"`
	Relatives  string         `json:"relatives"`
	Notes      string         `json:"notes"`
	Portrait   *string        `json:"portrait"`
	Artifacts  []SiteArtifact `json:"artifacts"`
	Groups     []string       `json:"groups"`
	TreeParent *string        `json:"treeParent"`
	TreeDashed bool           `json:"treeDashed"`
	Kinship    string         `json:"kinship"`
	SibMode    *string        `json:"sibMode"`
	Island     *string        `json:"island"`
	RelLabel   string         `json:"relLabel"`
}

type SiteRelation struct {
	A      string `json:"a"`
	B      string `json:"b"`
	Type   string `json:"type"`
	Status string `json:"status"`
}

type SiteRecord struct {
	ID      string `json:"id"`
	Title   string `json:"title"`
	Ref     string `json:"ref"`
	Date    string `json:"date"`
	Summary string `json:"summary"`
	Img     string `json:"img"`
	Thumb   string `json:"thumb"`
	Cat     string `json:"cat"`
}

type SiteData struct {
	Meta        SiteMeta                `json:"meta"`
	Counts      SiteCounts              `json:"counts"`
	BranchOrder []string                `json:"branchOrder"`
	Branches    map[string]BranchConfig `json:"branches"`
	Groups      []GroupConfig           `json:"groups"`
	Persons     []SitePerson            `json:"persons"`
	Rels        []SiteRelation          `json:"rels"`
	Records     []SiteRecord            `json:"records"`
	Letters     []LetterConfig          `json:"letters"`
	GedcomURL   string                  `json:"gedcomUrl"`
}
