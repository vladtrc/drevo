import * as d3 from 'd3';
import type { SiteData, SitePerson } from './types';
import { isSpine } from './colors';

export interface ArchiveGraph {
  probandId: string;
  byId: Record<string, SitePerson>;
  parentsOf: Record<string, string[]>;
  childrenOf: Record<string, string[]>;
  spousesOf: Record<string, string[]>;
  siblingsOf: Record<string, string[]>;
  root: d3.HierarchyNode<SitePerson>;
  nodeById: Record<string, d3.HierarchyNode<SitePerson>>;
  spineRoot: d3.HierarchyNode<SitePerson>;
  spineNodeById: Record<string, d3.HierarchyNode<SitePerson>>;
  spineIdSet: Set<string>;
  inwardSibsByParent: Record<string, SitePerson[]>;
  sameRingSibsByAnchor: Record<string, SitePerson[]>;
  nestedSibsByParent: Record<string, SitePerson[]>;
  brRank: Record<string, number>;
  spineAnchorFor: (pid: string) => string;
  getCollateralSibsOf: (pid: string) => SitePerson[];
  coreLineage: {
    pNode: d3.HierarchyNode<SitePerson> | null;
    fatherNode: d3.HierarchyNode<SitePerson> | null;
    motherNode: d3.HierarchyNode<SitePerson> | null;
    patGps: d3.HierarchyNode<SitePerson>[];
    matGps: d3.HierarchyNode<SitePerson>[];
    allGps: d3.HierarchyNode<SitePerson>[];
  };
  timelineCallouts: Set<string>;
}

export function buildArchiveGraph(data: SiteData): ArchiveGraph {
  const probandId = data.meta.proband || (data.persons[0]?.id ?? '');
  const byId: Record<string, SitePerson> = Object.fromEntries(data.persons.map((p) => [p.id, p]));
  const parentsOf: Record<string, string[]> = {};
  const childrenOf: Record<string, string[]> = {};
  const spousesOf: Record<string, string[]> = {};
  const siblingsOf: Record<string, string[]> = {};

  data.persons.forEach((p) => {
    parentsOf[p.id] = [];
    childrenOf[p.id] = [];
    spousesOf[p.id] = [];
    siblingsOf[p.id] = [];
  });

  data.rels.forEach((r) => {
    if (!byId[r.a] || !byId[r.b]) return;
    if (r.type === 'parent-of') {
      if (!parentsOf[r.b].includes(r.a)) parentsOf[r.b].push(r.a);
      if (!childrenOf[r.a].includes(r.b)) childrenOf[r.a].push(r.b);
    } else if (r.type === 'spouse-of') {
      if (!spousesOf[r.a].includes(r.b)) spousesOf[r.a].push(r.b);
      if (!spousesOf[r.b].includes(r.a)) spousesOf[r.b].push(r.a);
    } else if (r.type === 'sibling-of') {
      if (!siblingsOf[r.a].includes(r.b)) siblingsOf[r.a].push(r.b);
      if (!siblingsOf[r.b].includes(r.a)) siblingsOf[r.b].push(r.a);
    }
  });

  data.persons.forEach((p) => {
    const ch = childrenOf[p.id];
    if (ch && ch.length > 1) {
      for (let i = 0; i < ch.length; i++) {
        for (let j = i + 1; j < ch.length; j++) {
          if (!siblingsOf[ch[i]].includes(ch[j])) siblingsOf[ch[i]].push(ch[j]);
          if (!siblingsOf[ch[j]].includes(ch[i])) siblingsOf[ch[j]].push(ch[i]);
        }
      }
    }
  });

  const keys = data.branchOrder.length ? data.branchOrder : Object.keys(data.branches);
  const brRank: Record<string, number> = Object.fromEntries(keys.map((k, i) => [k, i]));
  brRank.proband = keys.length;

  const stratify = d3.stratify<SitePerson>()
    .id((d) => d.id)
    .parentId((d) => d.treeParent);

  const root = stratify(data.persons);
  root.sort(
    (a, b) =>
      ((brRank[a.data.branch] ?? 99) - (brRank[b.data.branch] ?? 99)) ||
      ((a.data.birth ?? 9999) - (b.data.birth ?? 9999))
  );
  const nodeById: Record<string, d3.HierarchyNode<SitePerson>> = {};
  root.each((n) => {
    nodeById[n.id!] = n;
  });

  const spinePersons = data.persons.filter(isSpine);
  const spineIdSet = new Set(spinePersons.map((p) => p.id));
  // Ensure every spine person's treeParent is inside spineIdSet (fallback to probandId)
  const sanitizedSpine = spinePersons.map((p) => {
    if (p.id === probandId) return { ...p, treeParent: null };
    if (p.treeParent && spineIdSet.has(p.treeParent)) return p;
    return { ...p, treeParent: probandId };
  });

  const spineRoot = stratify(sanitizedSpine.length ? sanitizedSpine : [data.persons[0]]);
  spineRoot.sort(
    (a, b) =>
      ((brRank[a.data.branch] ?? 99) - (brRank[b.data.branch] ?? 99)) ||
      ((a.data.birth ?? 9999) - (b.data.birth ?? 9999))
  );
  const spineNodeById: Record<string, d3.HierarchyNode<SitePerson>> = {};
  spineRoot.each((n) => {
    spineNodeById[n.id!] = n;
  });

  const inwardSibsByParent: Record<string, SitePerson[]> = {};
  const sameRingSibsByAnchor: Record<string, SitePerson[]> = {};
  const nestedSibsByParent: Record<string, SitePerson[]> = {};

  data.persons.forEach((p) => {
    if (p.kinship !== 'sibling') return;
    const tp = p.treeParent;
    if (!tp) return;
    if (p.sibMode === 'sameRing' && spineIdSet.has(tp)) {
      (sameRingSibsByAnchor[tp] ||= []).push(p);
    } else if (spineIdSet.has(tp)) {
      (inwardSibsByParent[tp] ||= []).push(p);
    } else {
      (nestedSibsByParent[tp] ||= []).push(p);
    }
  });
  const byBirth = (a: SitePerson, b: SitePerson) => (a.birth ?? 9999) - (b.birth ?? 9999);
  Object.values(inwardSibsByParent).forEach((arr) => arr.sort(byBirth));
  Object.values(sameRingSibsByAnchor).forEach((arr) => arr.sort(byBirth));
  Object.values(nestedSibsByParent).forEach((arr) => arr.sort(byBirth));

  const spineAnchorFor = (pid: string): string => {
    let cur: string | null = pid;
    const guard = new Set<string>();
    while (cur && !spineIdSet.has(cur) && !guard.has(cur)) {
      guard.add(cur);
      cur = byId[cur]?.treeParent ?? null;
    }
    return cur || probandId;
  };

  const getCollateralSibsOf = (pid: string): SitePerson[] => {
    const out: SitePerson[] = [];
    const seen = new Set<string>();
    const pushSub = (s: SitePerson) => {
      if (seen.has(s.id)) return;
      seen.add(s.id);
      out.push(s);
      (nestedSibsByParent[s.id] || []).forEach(pushSub);
    };
    (inwardSibsByParent[pid] || []).forEach(pushSub);
    (sameRingSibsByAnchor[pid] || []).forEach(pushSub);
    return out;
  };

  const pNode = spineNodeById[probandId] ?? null;
  const pChildren = pNode?.children ? pNode.children.slice() : [];
  const fatherNode = pChildren.find((c) => c.data.sex === 'M') || pChildren[0] || null;
  const motherNode =
    pChildren.find((c) => c !== fatherNode && c.data.sex === 'F') ||
    pChildren.find((c) => c !== fatherNode) ||
    null;

  const sortGp = (arr: d3.HierarchyNode<SitePerson>[]) =>
    arr.slice().sort((a, b) => {
      const sm = (a.data.sex === 'M' ? 0 : 1) - (b.data.sex === 'M' ? 0 : 1);
      return sm || ((brRank[a.data.branch] ?? 99) - (brRank[b.data.branch] ?? 99));
    });

  const patGps = fatherNode?.children ? sortGp(fatherNode.children) : [];
  const matGps = motherNode?.children ? sortGp(motherNode.children) : [];
  const allGps = [...patGps, ...matGps];

  // Key callouts for timeline
  const timelineCallouts = new Set<string>();
  if (probandId) timelineCallouts.add(probandId);
  [fatherNode, motherNode, ...allGps].forEach((n) => {
    if (n?.id) timelineCallouts.add(n.id);
  });
  const directSorted = data.persons
    .filter((p) => p.direct || p.id === probandId)
    .sort((a, b) => (a.birth ?? 9999) - (b.birth ?? 9999));
  for (const p of directSorted) {
    if (timelineCallouts.size >= 22) break;
    timelineCallouts.add(p.id);
  }

  return {
    probandId,
    byId,
    parentsOf,
    childrenOf,
    spousesOf,
    siblingsOf,
    root,
    nodeById,
    spineRoot,
    spineNodeById,
    spineIdSet,
    inwardSibsByParent,
    sameRingSibsByAnchor,
    nestedSibsByParent,
    brRank,
    spineAnchorFor,
    getCollateralSibsOf,
    coreLineage: { pNode, fatherNode, motherNode, patGps, matGps, allGps },
    timelineCallouts,
  };
}

export function hasMapPoint(p: SitePerson): boolean {
  return p.lat != null && p.lon != null;
}
