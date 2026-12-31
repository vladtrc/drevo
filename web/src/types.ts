export interface BranchConfig {
  name: string;
  sub: string;
  color: string;
}

export interface GroupConfig {
  section: string | null;
  id: string;
  title: string;
  sub: string;
}

export interface LetterConfig {
  title: string;
  desc: string;
  href: string;
}

export interface SiteMeta {
  title: string;
  subtitle: string;
  bio: string;
  proband: string;
  probandName: string;
  searchPlaceholder: string;
  minYear: number;
  maxYear: number;
  maxGen: number | null;
  publicMode: boolean;
}

export interface SiteCounts {
  direct: number;
  blood: number;
  nonblood: number;
  total: number;
  records: number;
}

export interface SiteArtifact {
  id: string;
  title: string;
  ref: string;
  date: string;
  img: string | null;
  url: string;
  scan_hidden: boolean;
}

export type Kinship = 'direct' | 'sibling' | 'ancestor_hyp' | 'inlaw' | 'godparent';

export interface SitePerson {
  id: string;
  sex: string;
  name: string;
  full_label: string;
  orig_name: string;
  branch: string;
  direct: boolean;
  living: string;
  confirmed: boolean;
  birth: number | null;
  death: number | null;
  end: number | null;
  lifespan: string;
  birth_text: string;
  death_text: string;
  place: string;
  places_full: string;
  lat: number | null;
  lon: number | null;
  occupation: string;
  relatives: string;
  notes: string;
  portrait: string | null;
  artifacts: SiteArtifact[];
  groups: string[];
  treeParent: string | null;
  treeDashed: boolean;
  kinship: Kinship;
  sibMode: string | null;
  island: string | null;
  relLabel: string;
}

export interface SiteRelation {
  a: string;
  b: string;
  type: 'parent-of' | 'spouse-of' | 'sibling-of';
  status: string;
}

export interface SiteRecord {
  id: string;
  title: string;
  ref: string;
  date: string;
  summary: string;
  img: string;
  thumb: string;
  cat: string;
}

export interface SiteData {
  meta: SiteMeta;
  counts: SiteCounts;
  branchOrder: string[];
  branches: Record<string, BranchConfig>;
  groups: GroupConfig[];
  persons: SitePerson[];
  rels: SiteRelation[];
  records: SiteRecord[];
  letters: LetterConfig[];
  gedcomUrl: string;
}

export type ViewMode = 'family' | 'tree' | 'time' | 'places' | 'records';
export type TreeScope = 'direct' | 'blood' | 'all';
export type DrawerMode = 'groups' | 'search' | null;

declare global {
  interface Window {
    __DREVO_DATA__?: SiteData;
  }
}
