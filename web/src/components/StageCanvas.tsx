import { createEffect, createSignal, onCleanup, onMount } from 'solid-js';
import * as d3 from 'd3';
import maplibregl from 'maplibre-gl';
import type { SiteData, SitePerson, TreeScope, ViewMode } from '../types';
import type { ArchiveGraph } from '../graph';
import { hasMapPoint } from '../graph';
import {
  branchColor,
  cssVar,
  isNonBlood,
  neutralFill,
  neutralStroke,
  nodeFill,
  nodeStroke,
  nodeStrokeW,
  softBranchColor,
  type ThemePalette,
} from '../colors';

export interface StageControlsHandle {
  flyToPerson: (pid: string) => void;
  zoomBy: (factor: number) => void;
  resetZoom: () => void;
}

interface StageCanvasProps {
  data: SiteData;
  graph: ArchiveGraph;
  palette: ThemePalette;
  dark: boolean;
  view: ViewMode;
  group: string;
  treeScope: TreeScope;
  branchFilter: string | null;
  selectedId: string | null;
  onOpenPerson: (id: string) => void;
  onToggleBranch: (br: string) => void;
  onSetGroup: (g: string) => void;
  onSetTreeScope: (s: TreeScope) => void;
  onControlsReady?: (handle: StageControlsHandle) => void;
}

interface NodePos {
  x: number;
  y: number;
  w: number;
  h: number;
  rot: number;
  op: number;
  rx: number;
  r?: number;
  ang?: number;
  xStart?: number;
  xEnd?: number;
  islandNode?: boolean;
}

interface IslandBox {
  id: string;
  title: string;
  sub: string;
  x: number;
  y: number;
  w: number;
  h: number;
  members: SitePerson[];
}

interface TreeMeta {
  R: number;
  cx: number;
  cy: number;
  ringRadii: number[];
  islands: IslandBox[];
  familyRows: { depth: number; y: number }[];
  branchSectors: { id: string; branch: string; a0: number; a1: number; mid: number }[];
  spineSpans: Record<string, [number, number]>;
  rimLabeledIds: Set<string>;
}

const BASE_RING_FRACS = [0, 0.056, 0.118, 0.252, 0.412, 0.558, 0.678, 0.77, 0.852, 0.928, 1.0];
const ROMANS = ['I', 'II', 'III', 'IV', 'V', 'VI', 'VII', 'VIII', 'IX', 'X', 'XI', 'XII', 'XIII'];

function buildRingFracs(maxDepth: number): number[] {
  const n = Math.max(4, maxDepth);
  if (n <= BASE_RING_FRACS.length - 1) {
    const slice = BASE_RING_FRACS.slice(0, n + 1);
    const last = slice[slice.length - 1] || 1;
    return slice.map((f) => f / last);
  }
  const out = [0, 0.054, 0.112];
  for (let d = 3; d <= n; d++) {
    const t = (d - 2) / (n - 2);
    out.push(0.112 + (1 - 0.112) * Math.pow(t, 0.82));
  }
  return out;
}

function spineStrokeW(depth: number, direct: boolean, hyp: boolean): number {
  const byD = [0, 2.3, 2.0, 1.85, 1.7, 1.58, 1.5, 1.45, 1.4, 1.35, 1.32];
  const base = byD[Math.min(depth || 1, byD.length - 1)];
  if (hyp) return Math.max(1.25, base - 0.18);
  return direct ? base : Math.max(1.3, base - 0.12);
}

function subtreeMaxDepth(node: d3.HierarchyNode<SitePerson>): number {
  let mx = node.depth;
  node.each((n) => {
    if (n.depth > mx) mx = n.depth;
  });
  return mx;
}

function shortRimName(p: SitePerson): string {
  const cleaned = p.name.replace(/\s*\([^)]*\)/g, '').trim();
  const parts = cleaned.split(/\s+/);
  const base = parts.length >= 2 ? `${parts[1]} ${parts[0]}` : cleaned;
  return p.birth ? `${base} · ${p.birth}` : base;
}

function shortInitialName(p: SitePerson): string {
  const parts = p.name.replace(/\s*\([^)]*\)/g, '').trim().split(/\s+/);
  if (parts.length >= 2) return `${parts[1][0]}. ${parts[0]}`;
  return parts[0] || p.id;
}

export function StageCanvas(props: StageCanvasProps) {
  let wrapEl: HTMLDivElement | undefined;
  let mapEl: HTMLDivElement | undefined;
  let svgEl: SVGSVGElement | undefined;
  let sparkEl: SVGSVGElement | undefined;
  let tooltipEl: HTMLDivElement | undefined;

  const [placeYear, setPlaceYear] = createSignal(props.data.meta.maxYear);
  const [playing, setPlaying] = createSignal(false);
  const [zoomK, setZoomK] = createSignal(1);

  let playTimer: number | null = null;
  let mapInstance: maplibregl.Map | null = null;
  let mapReady = false;
  let lastMeta: TreeMeta = {
    R: 220,
    cx: 400,
    cy: 300,
    ringRadii: [],
    islands: [],
    familyRows: [],
    branchSectors: [],
    spineSpans: {},
    rimLabeledIds: new Set(),
  };

  let gBg!: d3.Selection<SVGGElement, unknown, null, undefined>;
  let gLinks!: d3.Selection<SVGGElement, unknown, null, undefined>;
  let gHalos!: d3.Selection<SVGGElement, unknown, null, undefined>;
  let gNodes!: d3.Selection<SVGGElement, unknown, null, undefined>;
  let gLabels!: d3.Selection<SVGGElement, unknown, null, undefined>;
  let gViewport!: d3.Selection<SVGGElement, unknown, null, undefined>;
  let zoomBehavior!: d3.ZoomBehavior<SVGSVGElement, unknown>;
  let linkSel!: d3.Selection<SVGPathElement, d3.HierarchyLink<SitePerson>, SVGGElement, unknown>;
  let nodeSel!: d3.Selection<SVGRectElement, d3.HierarchyNode<SitePerson>, SVGGElement, unknown>;
  let currentPos: Record<string, NodePos> = {};
  let prevView: ViewMode | null = null;

  const minYear = () => props.data.meta.minYear || 1800;
  const maxYear = () => props.data.meta.maxYear || new Date().getFullYear();
  const timeMinYear = () => Math.floor((minYear() - 10) / 10) * 10;

  const effectiveTreeScope = (): TreeScope => {
    if (props.group === 'direct') return 'direct';
    if (
      props.group !== 'all' &&
      props.data.persons.some((p) => isNonBlood(p) && p.groups.includes(props.group))
    ) {
      return 'all';
    }
    return props.treeScope;
  };

  const getActiveSet = (): Set<string> => {
    const active = new Set<string>();
    const scope = effectiveTreeScope();
    props.graph.root.each((n) => {
      const p = n.data;
      if (props.view === 'tree') {
        if (scope === 'direct' && !p.direct) return;
        if (scope === 'blood' && isNonBlood(p)) return;
      }
      const okG = props.group === 'all' || p.groups.includes(props.group);
      const okB = !props.branchFilter || p.branch === props.branchFilter || p.id === props.graph.probandId;
      if (okG && okB) {
        active.add(p.id);
        if (props.group !== 'all') {
          let cur = n.parent;
          while (cur) {
            active.add(cur.id!);
            cur = cur.parent;
          }
        }
      }
    });
    return active;
  };

  const stageSize = () => ({
    w: Math.max(320, wrapEl?.clientWidth || window.innerWidth),
    h: Math.max(300, wrapEl?.clientHeight || window.innerHeight - 92),
  });

  const fallbackGeo = (lat: number, lon: number, w: number, h: number) => {
    const xn = lon <= 68 ? (lon - 20) / 56 : 0.857 + ((lon - 68) / 82) * 0.143;
    const yn = (64 - lat) / 24;
    return { x: 70 + xn * (w - 140), y: 40 + yn * (h - 130) };
  };

  const geoToScreen = (lat: number, lon: number, w: number, h: number) => {
    if (mapInstance && mapReady) {
      const pt = mapInstance.project([lon, lat]);
      return { x: pt.x, y: pt.y };
    }
    return fallbackGeo(lat, lon, w, h);
  };

  const nodeFoliageWeight = (node: d3.HierarchyNode<SitePerson>, includeSibs: boolean): number => {
    const ch = node.children || [];
    const sibs = includeSibs ? props.graph.getCollateralSibsOf(node.id!).length : 0;
    const sibW = sibs > 0 ? Math.min(0.95, 0.28 + sibs * 0.11) : 0;
    if (!ch.length) return 1.0 + sibW;
    let chW = 0;
    ch.forEach((c) => {
      chW += nodeFoliageWeight(c, includeSibs);
    });
    return Math.max(chW, 0.95 + sibW);
  };

  const sortRadialChildren = (
    node: d3.HierarchyNode<SitePerson>,
    dir: 'asc' | 'desc' | 'neutral'
  ): d3.HierarchyNode<SitePerson>[] => {
    const ch = (node.children || []).slice();
    if (ch.length <= 1) return ch;
    if (dir === 'asc') {
      ch.sort((a, b) => subtreeMaxDepth(a) - subtreeMaxDepth(b) || (a.data.birth ?? 0) - (b.data.birth ?? 0));
    } else if (dir === 'desc') {
      ch.sort((a, b) => subtreeMaxDepth(b) - subtreeMaxDepth(a) || (a.data.birth ?? 0) - (b.data.birth ?? 0));
    } else {
      ch.sort((a, b) => (a.data.birth ?? 0) - (b.data.birth ?? 0));
    }
    return ch;
  };

  const assignSectorAngles = (
    node: d3.HierarchyNode<SitePerson>,
    a0: number,
    a1: number,
    outAngles: Record<string, number>,
    outSpans: Record<string, [number, number]>,
    includeSibs: boolean,
    dir: 'asc' | 'desc' | 'neutral'
  ) => {
    outSpans[node.id!] = [a0, a1];
    const ch = sortRadialChildren(node, dir);
    if (!ch.length) {
      outAngles[node.id!] = (a0 + a1) / 2;
      return;
    }
    const weights = ch.map((c) => nodeFoliageWeight(c, includeSibs));
    const totalW = d3.sum(weights) || 1;
    let cur = a0;
    ch.forEach((c, i) => {
      const span = (a1 - a0) * (weights[i] / totalW);
      assignSectorAngles(c, cur, cur + span, outAngles, outSpans, includeSibs, dir);
      cur += span;
    });
    const childAngs = ch.map((c) => outAngles[c.id!]);
    outAngles[node.id!] = ((d3.min(childAngs) ?? a0) + (d3.max(childAngs) ?? a1)) / 2;
  };

  const computeViewCoords = (view: ViewMode): Record<string, NodePos> => {
    const { w, h } = stageSize();
    const pos: Record<string, NodePos> = {};
    const g = props.graph;
    const core = g.coreLineage;

    if (view === 'family') {
      const yFocus = h - 186;
      const yParents = h - 246;
      const yGrand = h - 308;
      const crownTop = 34;
      const globalMaxD = Math.max(5, d3.max(g.spineRoot.descendants(), (d) => d.depth) || 6);
      const stepY = (yGrand - crownTop) / (globalMaxD - 2);
      const depthY = (d: number) => (d === 0 ? yFocus : d === 1 ? yParents : yGrand - (d - 2) * stepY);

      lastMeta.familyRows = [];
      for (let d = 2; d <= globalMaxD; d++) {
        lastMeta.familyRows.push({ depth: d, y: depthY(d) });
      }

      if (g.probandId) {
        pos[g.probandId] = { x: w / 2, y: yFocus, w: 18, h: 7.5, rot: 0, op: 1, rx: 3.75 };
        const pSibs = (g.sameRingSibsByAnchor[g.probandId] || []).concat(
          g.inwardSibsByParent[g.probandId] || []
        );
        pSibs.forEach((s, idx) => {
          pos[s.id] = { x: w / 2 + 28 + idx * 14, y: yFocus, w: 7.2, h: 7.2, rot: 0, op: 0.78, rx: 3.6 };
        });
      }

      const pLeft = core.motherNode ? w * 0.295 : w * 0.5;
      const pRight = core.fatherNode ? w * 0.705 : w * 0.5;
      if (core.fatherNode) {
        pos[core.fatherNode.id!] = { x: pLeft, y: yParents, w: 16, h: 6.5, rot: 0, op: 1, rx: 3.25 };
      }
      if (core.motherNode) {
        pos[core.motherNode.id!] = { x: pRight, y: yParents, w: 16, h: 6.5, rot: 0, op: 1, rx: 3.25 };
      }

      const gpNodes = core.allGps;
      const padX = Math.max(44, w * 0.055);
      const colCount = Math.max(1, gpNodes.length);
      const colW = (w - padX * 2) / colCount;

      gpNodes.forEach((gpNode, idx) => {
        const gpId = gpNode.id!;
        const cx = padX + colW * (idx + 0.5);
        pos[gpId] = { x: cx, y: yGrand, w: 15, h: 6.2, rot: 0, op: 1, rx: 3.1 };
        if (!gpNode.children || !gpNode.children.length) return;

        const subTree = d3
          .tree<SitePerson>()
          .size([Math.max(40, colW - 34), 100])
          .separation((a, b) => (a.parent === b.parent ? 1.15 : 1.45));
        const subRoot = gpNode.copy();
        subTree(subRoot);

        subRoot.descendants().forEach((sn) => {
          const sid = sn.data.id;
          if (sid === gpId) return;
          const absDepth = sn.depth + 2;
          const gx = padX + colW * idx + 17 + (sn.x ?? 0);
          const gy = depthY(absDepth);
          const bw = sn.data.direct ? (absDepth <= 3 ? 14 : 12.5) : 11;
          const bh = sn.data.direct ? (absDepth <= 3 ? 5.6 : 5.0) : 4.5;
          pos[sid] = { x: gx, y: gy, w: bw, h: bh, rot: 0, op: 1, rx: bh / 2 };
        });
      });

      Object.entries(g.inwardSibsByParent).forEach(([parId, sibs]) => {
        const pp = pos[parId];
        if (!pp) return;
        const k = sibs.length;
        sibs.forEach((s, i) => {
          if (pos[s.id]) return;
          const row = k >= 5 && i >= 3 ? 1 : 0;
          const cols = k >= 5 ? (row === 0 ? 3 : k - 3) : k;
          const ci = k >= 5 && row === 1 ? i - 3 : i;
          const dx = (ci - (cols - 1) / 2) * 9.5;
          const dy = 13 + row * 9;
          pos[s.id] = { x: pp.x + dx, y: pp.y + dy, w: 6.4, h: 6.4, rot: 0, op: 0.78, rx: 3.2 };
        });
      });
      Object.entries(g.sameRingSibsByAnchor).forEach(([ancId, sibs]) => {
        const ap = pos[ancId];
        if (!ap) return;
        sibs.forEach((s, i) => {
          if (pos[s.id]) return;
          pos[s.id] = { x: ap.x + (i + 1) * 10, y: ap.y + 1, w: 6.2, h: 6.2, rot: 0, op: 0.72, rx: 3.1 };
        });
      });
      for (let pass = 0; pass < 3; pass++) {
        Object.entries(g.nestedSibsByParent).forEach(([ancId, sibs]) => {
          const ap = pos[ancId];
          if (!ap) return;
          sibs.forEach((s, i) => {
            if (pos[s.id]) return;
            pos[s.id] = { x: ap.x + (i + 0.5) * 9, y: ap.y + 11, w: 5.8, h: 5.8, rot: 0, op: 0.65, rx: 2.9 };
          });
        });
      }

      const showNonBloodInFamily =
        props.group !== 'all' &&
        props.data.persons.some((p) => isNonBlood(p) && p.groups.includes(props.group));
      props.data.persons.forEach((p) => {
        if (!pos[p.id]) {
          const parPos = (p.treeParent ? pos[p.treeParent] : null) || { x: w - 40, y: h - 220 };
          pos[p.id] = {
            x: Math.min(w - 24, Math.max(24, parPos.x + 18)),
            y: Math.min(h - 60, Math.max(28, parPos.y + 10)),
            w: 7,
            h: 7,
            rot: 45,
            op: showNonBloodInFamily ? 0.88 : 0,
            rx: 1.4,
          };
        }
      });
    } else if (view === 'tree') {
      const scope = effectiveTreeScope();
      const includeSibs = scope !== 'direct';
      const topSpace = 18;
      const botSpace = 18;
      const availH = h - topSpace - botSpace;
      const labelReserve =
        scope === 'all'
          ? Math.min(220, Math.max(170, w * 0.175))
          : w >= 1100
            ? 196
            : w >= 860
              ? 168
              : 124;
      const availW = Math.max(280, w - labelReserve * 2);
      const R = Math.max(150, Math.min(availW * 0.485, availH * 0.468));
      const cx = w / 2;
      const cy = topSpace + availH / 2;

      const maxSpineDepth = d3.max(g.spineRoot.descendants(), (n) => n.depth) || 8;
      const ringFracs = buildRingFracs(maxSpineDepth);
      const ringRadii = ringFracs.map((f) => f * R);

      const DEG = Math.PI / 180;
      const gapTop = 12;
      const gapBot = 10;
      const gapSide = 7;
      const angles: Record<string, number> = {};
      if (g.probandId) angles[g.probandId] = 0;
      const spineSpans: Record<string, [number, number]> = {};
      const branchSectors: TreeMeta['branchSectors'] = [];

      const layoutHalf = (
        gpList: d3.HierarchyNode<SitePerson>[],
        startDeg: number,
        endDeg: number,
        isRight: boolean
      ): [number, number] => {
        if (!gpList.length) return [startDeg * DEG, endDeg * DEG];
        const totalGap = gapSide * Math.max(0, gpList.length - 1);
        const budget = endDeg - startDeg - totalGap;
        const weights = gpList.map((n) => Math.max(1, nodeFoliageWeight(n, includeSibs)));
        const sumW = d3.sum(weights) || 1;
        let curDeg = startDeg;
        gpList.forEach((n, idx) => {
          const rawSpan = budget * (weights[idx] / sumW);
          const minSpan = Math.min(48, budget / gpList.length);
          const spanDeg = gpList.length === 1 ? budget : Math.max(minSpan, rawSpan);
          const a0 = curDeg * DEG;
          const a1 = (curDeg + spanDeg) * DEG;
          const dir = isRight ? (idx === 0 ? 'neutral' : 'desc') : idx === 0 ? 'asc' : 'neutral';
          assignSectorAngles(n, a0, a1, angles, spineSpans, includeSibs, dir);
          branchSectors.push({ id: n.id!, branch: n.data.branch, a0, a1, mid: (a0 + a1) / 2 });
          curDeg += spanDeg + gapSide;
        });
        return [startDeg * DEG, endDeg * DEG];
      };

      if (core.matGps.length || core.patGps.length) {
        const rightSpan = layoutHalf(core.matGps, -90 + gapTop / 2, 90 - gapBot / 2, true);
        const leftSpan = layoutHalf(core.patGps.slice().reverse(), 90 + gapBot / 2, 270 - gapTop / 2, false);
        if (core.motherNode) {
          angles[core.motherNode.id!] = 0;
          spineSpans[core.motherNode.id!] = rightSpan;
        }
        if (core.fatherNode) {
          angles[core.fatherNode.id!] = Math.PI;
          spineSpans[core.fatherNode.id!] = leftSpan;
        }
      } else if (g.spineRoot.children && g.spineRoot.children.length) {
        assignSectorAngles(g.spineRoot, -Math.PI, Math.PI, angles, spineSpans, includeSibs, 'neutral');
      }

      lastMeta = {
        R,
        cx,
        cy,
        ringRadii,
        islands: [],
        familyRows: [],
        branchSectors,
        spineSpans,
        rimLabeledIds: new Set(),
      };

      const spinePos: Record<string, NodePos> = {};
      g.spineRoot.descendants().forEach((n) => {
        const nid = n.data.id;
        const ang = angles[nid] !== undefined ? angles[nid] : (n.parent ? angles[n.parent.id!] || 0 : 0);
        const r = ringRadii[Math.min(n.depth, ringRadii.length - 1)];
        const x = cx + Math.cos(ang) * r;
        const y = cy + Math.sin(ang) * r;
        const deg = (ang * 180) / Math.PI + 90;
        const bw =
          n.depth === 0 ? 10 : n.depth === 1 ? 10 : n.depth === 2 ? 12 : n.data.direct ? 14 : 11.5;
        const bh = n.depth === 0 ? 10 : n.depth <= 2 ? 5.2 : n.data.direct ? 5.6 : 4.6;
        const item: NodePos = {
          x,
          y,
          r,
          ang,
          w: bw,
          h: bh,
          rot: n.depth === 0 ? 0 : deg,
          op: scope === 'direct' && !n.data.direct ? 0 : 1,
          rx: n.depth === 0 ? 5 : bh / 2,
        };
        spinePos[nid] = item;
        pos[nid] = item;
      });

      props.data.persons.forEach((p) => {
        if (p.kinship !== 'sibling') return;
        const anc = spinePos[g.spineAnchorFor(p.id)] || { x: cx, y: cy, r: 0, ang: 0 };
        pos[p.id] = { x: anc.x, y: anc.y, r: anc.r, ang: anc.ang, w: 6, h: 6, rot: 0, op: 0, rx: 3 };
      });

      const showIslands = scope === 'all';
      const islandSpecs: Record<string, { title: string; sub: string; side: 'left' | 'right'; prefY: number }> = {
        inlaws: { title: 'Свойственники', sub: 'связанные семьи', side: 'right', prefY: 0.72 },
        godparents: { title: 'Крёстные и свидетели', sub: 'восприемники и поручители', side: 'left', prefY: 0.82 },
      };
      const groupedNonBlood: Record<string, SitePerson[]> = {};
      props.data.persons.filter(isNonBlood).forEach((p) => {
        const key = p.island || (p.kinship === 'godparent' ? 'godparents' : 'inlaws');
        if (!islandSpecs[key]) {
          islandSpecs[key] = { title: key, sub: 'связанная ветвь', side: 'right', prefY: 0.45 };
        }
        (groupedNonBlood[key] ||= []).push(p);
      });

      const boxW = Math.min(208, Math.max(156, labelReserve + 12));
      Object.entries(groupedNonBlood).forEach(([key, members]) => {
        if (!members.length) return;
        const spec = islandSpecs[key];
        const cols = members.length <= 2 ? members.length : members.length <= 4 ? 2 : 3;
        const rows = Math.ceil(members.length / cols);
        const boxH = 38 + rows * 34;
        const bx =
          spec.side === 'left'
            ? Math.max(12, Math.min(cx - R - boxW - 14, 18))
            : Math.min(w - boxW - 12, Math.max(cx + R + 14, w - boxW - 18));
        const minTop = spec.side === 'right' ? 128 : topSpace + 12;
        const by = Math.max(minTop, Math.min(h - boxH - 52, topSpace + availH * spec.prefY - boxH / 2));
        if (showIslands) {
          lastMeta.islands.push({ id: key, title: spec.title, sub: spec.sub, x: bx, y: by, w: boxW, h: boxH, members });
        }
        members.forEach((m, idx) => {
          const col = idx % cols;
          const row = Math.floor(idx / cols);
          const mx = bx + (boxW / (cols + 1)) * (col + 1);
          const my = by + 46 + row * 34;
          pos[m.id] = {
            x: mx,
            y: my,
            w: 7.6,
            h: 7.6,
            rot: 45,
            op: showIslands ? 0.94 : 0,
            rx: 1.4,
            islandNode: true,
          };
        });
      });

      props.data.persons.forEach((p) => {
        if (!pos[p.id]) pos[p.id] = { x: cx, y: cy, w: 6, h: 6, rot: 0, op: 0, rx: 3 };
      });
    } else if (view === 'time') {
      const leftPad = 36;
      const rightLabelSpace = Math.min(215, Math.max(175, w * 0.24));
      const x0 = leftPad;
      const x1 = w - rightLabelSpace;
      const xScale = d3.scaleLinear().domain([timeMinYear(), maxYear()]).range([x0, x1]).clamp(true);

      const ordered: d3.HierarchyNode<SitePerson>[] = [];
      const collect = (n: d3.HierarchyNode<SitePerson> | null) => {
        if (!n) return;
        ordered.push(n);
        if (n.children) n.children.forEach(collect);
      };
      const collectPost = (n: d3.HierarchyNode<SitePerson> | null, arr: d3.HierarchyNode<SitePerson>[]) => {
        if (!n) return;
        if (n.children) n.children.forEach((c) => collectPost(c, arr));
        arr.push(n);
      };
      const fNode = core.fatherNode ? (g.root.children || []).find((c) => c.id === core.fatherNode!.id) || null : null;
      const mNode = core.motherNode ? (g.root.children || []).find((c) => c.id === core.motherNode!.id) || null : null;
      const pat: d3.HierarchyNode<SitePerson>[] = [];
      collectPost(fNode, pat);
      pat.forEach((n) => ordered.push(n));
      ordered.push(g.root);
      collect(mNode);
      const seenO = new Set(ordered.map((n) => n.id!));
      g.root.descendants().forEach((n) => {
        if (!seenO.has(n.id!)) ordered.push(n);
      });

      const activeSet = getActiveSet();
      const callouts = g.timelineCallouts;
      const minLabelGap = 15.5;
      const rawY: number[] = [];
      let curY = 0;
      let lastLabelY = -999;
      ordered.forEach((n, i) => {
        const isLbl = callouts.has(n.id!) && activeSet.has(n.id!);
        if (i > 0) curY += 5.6;
        if (isLbl && curY - lastLabelY < minLabelGap) curY = lastLabelY + minLabelGap;
        if (isLbl) lastLabelY = curY;
        rawY.push(curY);
      });

      const topPad = 20;
      const botPad = 42;
      const availH = h - topPad - botPad;
      const totalRaw = Math.max(1, rawY[rawY.length - 1] || 1);
      const scaleY = totalRaw > availH ? availH / totalRaw : Math.min(1.35, availH / totalRaw);
      const finalY = rawY.map((y) => topPad + y * scaleY);
      const effGap = 13.8;
      let prevLY = -999;
      for (let i = 0; i < ordered.length; i++) {
        const isLbl = callouts.has(ordered[i].id!) && activeSet.has(ordered[i].id!);
        if (isLbl && finalY[i] < prevLY + effGap) {
          const shift = prevLY + effGap - finalY[i];
          for (let j = i; j < ordered.length; j++) finalY[j] += shift;
        }
        if (isLbl) prevLY = finalY[i];
      }
      const maxFY = finalY[finalY.length - 1] || topPad;
      if (maxFY > h - botPad) {
        const k = (h - botPad - topPad) / Math.max(1, maxFY - topPad);
        for (let i = 0; i < finalY.length; i++) finalY[i] = topPad + (finalY[i] - topPad) * k;
      }

      ordered.forEach((n, i) => {
        const p = n.data;
        const bx = p.birth == null ? x0 : xScale(p.birth);
        const ex = p.end == null ? bx + 2 : Math.max(bx + 9, xScale(p.end));
        const y = finalY[i];
        const bh = n.id === g.probandId ? 7.2 : p.direct ? 5.8 : p.confirmed ? 4.2 : 3.8;
        pos[p.id] = {
          x: (bx + ex) / 2,
          y,
          xStart: bx,
          xEnd: ex,
          w: p.birth == null ? 0 : ex - bx,
          h: bh,
          rot: 0,
          op: p.birth == null ? 0 : 1,
          rx: bh / 2,
        };
      });
    } else if (view === 'places') {
      const clusters: Record<string, SitePerson[]> = {};
      props.data.persons.forEach((p) => {
        if (!hasMapPoint(p)) return;
        const key = `${p.lat!.toFixed(2)},${p.lon!.toFixed(2)}`;
        (clusters[key] ||= []).push(p);
      });
      const yr = placeYear();
      props.data.persons.forEach((p) => {
        if (!hasMapPoint(p)) {
          pos[p.id] = { x: w / 2, y: h / 2, w: 0, h: 0, rot: 0, op: 0, rx: 4 };
          return;
        }
        const pt = geoToScreen(p.lat!, p.lon!, w, h);
        const key = `${p.lat!.toFixed(2)},${p.lon!.toFixed(2)}`;
        const arr = clusters[key];
        const idx = arr.indexOf(p);
        const ring = idx === 0 ? 0 : Math.ceil(idx / 8);
        const angle = (idx % 8) * ((Math.PI * 2) / Math.min(8, arr.length)) + ring * 0.45;
        const rad = ring === 0 ? 0 : 6 + ring * 6;
        const visible = p.birth != null && p.birth <= yr;
        const aliveNow = visible && (p.end ?? p.birth!) >= yr;
        const sz = aliveNow ? 10 : 7.5;
        pos[p.id] = {
          x: pt.x + Math.cos(angle) * rad,
          y: pt.y + Math.sin(angle) * rad,
          w: sz,
          h: sz,
          rot: 0,
          op: visible ? (aliveNow ? 1 : 0.45) : 0,
          rx: sz / 2,
        };
      });
    }
    return pos;
  };

  const linkPath = (l: d3.HierarchyLink<SitePerson>, pos: Record<string, NodePos>, view: ViewMode): string => {
    const a = pos[l.source.id!];
    const b = pos[l.target.id!];
    if (!a || !b) return '';
    if (view === 'family') {
      const my = (a.y + b.y) / 2;
      return `M${a.x},${a.y} C${a.x},${my} ${b.x},${my} ${b.x},${b.y}`;
    }
    if (view === 'tree') {
      if (b.islandNode) {
        const mx = (a.x + b.x) / 2;
        const my = (a.y + b.y) / 2;
        return `M${a.x},${a.y} Q${mx},${my} ${b.x},${b.y}`;
      }
      if (a.r !== undefined && b.r !== undefined && a.ang !== undefined && b.ang !== undefined) {
        const { cx, cy } = lastMeta;
        const rMid = (a.r + b.r) * 0.5;
        const c1x = cx + Math.cos(a.ang) * rMid;
        const c1y = cy + Math.sin(a.ang) * rMid;
        const c2x = cx + Math.cos(b.ang) * rMid;
        const c2y = cy + Math.sin(b.ang) * rMid;
        return `M${a.x},${a.y} C${c1x},${c1y} ${c2x},${c2y} ${b.x},${b.y}`;
      }
      return `M${a.x},${a.y} L${b.x},${b.y}`;
    }
    if (view === 'time') {
      const bx = b.xStart ?? b.x;
      const sx = a.xStart ?? a.x;
      const jx = Math.min(bx, sx) - 8;
      return `M${sx},${a.y} H${jx} V${b.y} H${bx}`;
    }
    if (view === 'places') {
      const mx = (a.x + b.x) / 2;
      const my = (a.y + b.y) / 2 - Math.hypot(b.x - a.x, b.y - a.y) * 0.16;
      return `M${a.x},${a.y} Q${mx},${my} ${b.x},${b.y}`;
    }
    return `M${a.x},${a.y} L${b.x},${b.y}`;
  };

  const nodeBaseOpacity = (
    n: d3.HierarchyNode<SitePerson>,
    activeSet: Set<string>,
    pos: Record<string, NodePos>
  ): number => {
    const pt = pos[n.id!];
    if (!pt || pt.op <= 0) return 0;
    return activeSet.has(n.id!) ? pt.op : 0.08;
  };

  const linkBaseOpacity = (
    l: d3.HierarchyLink<SitePerson>,
    v: ViewMode,
    activeSet: Set<string>,
    pos: Record<string, NodePos>
  ): number => {
    const s = l.source.data;
    const t = l.target.data;
    const pa = pos[s.id];
    const pb = pos[t.id];
    if (!pa || !pb || pa.op <= 0 || pb.op <= 0) return 0;
    if (!activeSet.has(s.id) || !activeSet.has(t.id)) return 0.04;
    if (v === 'family') {
      const showNonBlood =
        props.group !== 'all' &&
        props.data.persons.some((p) => isNonBlood(p) && p.groups.includes(props.group));
      if (!showNonBlood && (isNonBlood(s) || isNonBlood(t))) return 0;
      if (t.kinship === 'sibling') return 0.44;
      return t.treeDashed ? 0.56 : 0.8;
    }
    if (v === 'tree') {
      const scope = effectiveTreeScope();
      if (scope !== 'all' && (isNonBlood(s) || isNonBlood(t))) return 0;
      if (scope === 'direct' && (!s.direct || !t.direct)) return 0;
      if (isNonBlood(t)) return 0.45;
      if (t.kinship === 'sibling') return 0;
      return t.treeDashed ? 0.72 : 0.9;
    }
    if (v === 'places') {
      const yr = placeYear();
      return s.birth != null && t.birth != null && s.birth <= yr && t.birth <= yr ? 0.42 : 0;
    }
    if (v === 'time') {
      if (s.birth == null || t.birth == null) return 0;
      return t.treeDashed ? 0.28 : 0.45;
    }
    return t.treeDashed ? 0.5 : 0.72;
  };

  const showTooltip = (ev: MouseEvent, p: SitePerson) => {
    if (!tooltipEl) return;
    const br = props.data.branches[p.branch];
    const sub = [p.lifespan, p.place].filter(Boolean).join(' · ');
    const kin = p.relLabel || br?.name || '';
    const colCnt =
      props.view === 'tree' && effectiveTreeScope() !== 'direct' && props.graph.spineIdSet.has(p.id)
        ? props.graph.getCollateralSibsOf(p.id).length
        : 0;
    const colHint =
      colCnt > 0
        ? `<div class="ts" style="opacity:0.92;margin-top:3px">+${colCnt} в боковой ветви · список по клику</div>`
        : '';
    tooltipEl.innerHTML =
      `<strong>${p.name}</strong>` +
      (sub ? `<div class="ts">${sub}</div>` : '') +
      (kin ? `<div class="ts" style="opacity:0.85">${kin}</div>` : '') +
      colHint;
    tooltipEl.style.left = `${Math.min(window.innerWidth - 270, ev.clientX + 14)}px`;
    tooltipEl.style.top = `${Math.min(window.innerHeight - 105, ev.clientY + 14)}px`;
    tooltipEl.classList.add('show');
  };

  const hideTooltip = () => {
    tooltipEl?.classList.remove('show');
  };

  const highlightChain = (d: d3.HierarchyNode<SitePerson> | null) => {
    if (!nodeSel || !linkSel) return;
    const v = props.view;
    const activeSet = getActiveSet();
    const pos = currentPos;
    if (!d) {
      nodeSel.attr('opacity', (n) => nodeBaseOpacity(n, activeSet, pos));
      linkSel.attr('stroke-opacity', (l) => linkBaseOpacity(l, v, activeSet, pos));
      return;
    }
    const chain = new Set<string>([d.id!]);
    let cur: d3.HierarchyNode<SitePerson> | null = d;
    while (cur) {
      chain.add(cur.id!);
      cur = cur.parent;
    }
    d.descendants().forEach((n) => chain.add(n.id!));
    nodeSel.attr('opacity', (n) => {
      const base = nodeBaseOpacity(n, activeSet, pos);
      if (base <= 0) return 0;
      return chain.has(n.id!) ? Math.max(base, 0.95) : Math.min(base, 0.1);
    });
    linkSel.attr('stroke-opacity', (l) => {
      const base = linkBaseOpacity(l, v, activeSet, pos);
      if (base <= 0) return 0;
      return chain.has(l.source.id!) && chain.has(l.target.id!) ? 0.92 : Math.min(base, 0.05);
    });
  };

  const renderSparkline = () => {
    if (!sparkEl) return;
    const sw = Math.max(260, sparkEl.getBoundingClientRect().width || 560);
    const sh = 48;
    const sp = d3.select(sparkEl).attr('viewBox', `0 0 ${sw} ${sh}`);
    sp.selectAll('*').remove();

    const lo = minYear();
    const hi = maxYear();
    const x = d3.scaleLinear().domain([lo, hi]).range([10, sw - 10]);
    const stepS = Math.max(1, Math.round((hi - lo) / 80));
    const years = d3.range(lo, hi + 1, stepS);
    const counts = years.map((yr) => ({
      yr,
      c: props.data.persons.filter((p) => p.birth != null && p.birth <= yr && (p.end ?? p.birth) >= yr).length,
    }));
    const y = d3.scaleLinear().domain([0, d3.max(counts, (d) => d.c) || 1]).range([sh - 16, 4]);
    const area = d3
      .area<{ yr: number; c: number }>()
      .x((d) => x(d.yr))
      .y0(sh - 16)
      .y1((d) => y(d.c))
      .curve(d3.curveMonotoneX);

    sp.append('path').datum(counts).attr('d', area).attr('fill', cssVar('--line'));
    const curYr = placeYear();
    const activeCounts = counts.filter((d) => d.yr <= curYr);
    if (activeCounts.length > 1) {
      sp.append('path').datum(activeCounts).attr('d', area).attr('fill', cssVar('--muted')).attr('opacity', 0.48);
    }
    const cx = x(curYr);
    const ink = cssVar('--ink');
    sp.append('line').attr('x1', cx).attr('y1', 2).attr('x2', cx).attr('y2', sh - 14).attr('stroke', ink).attr('stroke-width', 1.8);
    sp.append('circle').attr('cx', cx).attr('cy', sh - 16).attr('r', 3.5).attr('fill', ink);

    const spanP = Math.max(20, hi - lo);
    const stepL = spanP > 250 ? 50 : spanP > 100 ? 25 : 20;
    d3.range(Math.ceil(lo / stepL) * stepL, hi + 1, stepL).forEach((yr) => {
      sp.append('text')
        .attr('x', x(yr))
        .attr('y', sh - 3)
        .attr('text-anchor', 'middle')
        .attr('font-size', 10)
        .attr('fill', cssVar('--muted'))
        .text(yr);
    });
  };

  const stopPlay = () => {
    setPlaying(false);
    if (playTimer !== null) {
      window.clearInterval(playTimer);
      playTimer = null;
    }
  };

  const togglePlay = () => {
    if (playing()) {
      stopPlay();
      return;
    }
    const lo = minYear();
    const hi = maxYear();
    if (placeYear() >= hi - 2) setPlaceYear(lo);
    setPlaying(true);
    const stepAnim = Math.max(1, Math.round((hi - lo) / 60));
    playTimer = window.setInterval(() => {
      const next = Math.min(hi, placeYear() + stepAnim);
      setPlaceYear(next);
      if (next >= hi) stopPlay();
    }, 90);
  };

  const initMap = () => {
    if (mapInstance || !mapEl) return;
    try {
      const pts = props.data.persons.filter(hasMapPoint);
      let initCenter: [number, number] = [48.5, 54.0];
      let initZoom = 3.5;
      if (pts.length) {
        const avgLon = d3.mean(pts, (p) => p.lon!) ?? 48.5;
        const avgLat = d3.mean(pts, (p) => p.lat!) ?? 54.0;
        const span = Math.max(
          (d3.max(pts, (p) => p.lon!) ?? 0) - (d3.min(pts, (p) => p.lon!) ?? 0),
          (d3.max(pts, (p) => p.lat!) ?? 0) - (d3.min(pts, (p) => p.lat!) ?? 0)
        );
        initCenter = [avgLon, avgLat];
        initZoom = span < 2 ? 7.0 : span < 8 ? 5.2 : span < 20 ? 4.2 : 3.3;
      }
      const map = new maplibregl.Map({
        container: mapEl,
        style: 'https://tiles.openfreemap.org/styles/positron',
        center: initCenter,
        zoom: initZoom,
        attributionControl: {},
      });
      const stripBorders = () => {
        const style = map.getStyle();
        if (!style || !style.layers) return;
        for (const layer of style.layers) {
          const sl = (layer as { 'source-layer'?: string })['source-layer'];
          if (sl === 'boundary' || /boundary|border/i.test(layer.id)) {
            if (map.getLayer(layer.id)) map.removeLayer(layer.id);
          }
        }
      };
      map.on('style.load', stripBorders);
      map.on('load', () => {
        stripBorders();
        mapReady = true;
        if (props.view === 'places') {
          svgEl?.classList.add('pass-through');
          d3.select(svgEl!).call(zoomBehavior.transform, d3.zoomIdentity);
          gBg.selectAll('*').remove();
          renderView(false);
        }
      });
      map.on('move', () => {
        if (props.view === 'places' && mapReady) renderView(false);
      });
      map.on('zoom', () => {
        if (props.view === 'places' && mapReady) renderView(false);
      });
      mapInstance = map;
    } catch {
      // Offline fallback vector map works seamlessly
    }
  };

  const renderView = (animate: boolean) => {
    if (!svgEl) return;
    const v = props.view;
    const { w, h } = stageSize();
    const dark = props.dark;
    const pal = props.palette;
    const g = props.graph;
    const scope = effectiveTreeScope();
    const activeSet = getActiveSet();

    d3.select(svgEl).attr('viewBox', `0 0 ${w} ${h}`);
    hideTooltip();
    linkSel?.interrupt();
    nodeSel?.interrupt();
    // Halos and labels are drawn at their final position, so an interrupted fade must not leave them half-transparent
    [gHalos, gLabels].forEach((layer) => layer.interrupt().attr('opacity', null));

    if (v === 'records') return;

    const pos = computeViewCoords(v);
    currentPos = pos;

    gBg.selectAll('*').remove();
    gHalos.selectAll('*').remove();
    gLabels.selectAll('*').remove();

    const inkCol = cssVar('--ink');
    const mutedCol = cssVar('--muted');
    const ringCol = cssVar('--ring');
    const ringTxt = cssVar('--ring-text');
    const diskCol = cssVar('--disk');
    const diskStroke = cssVar('--disk-stroke');
    const bgCol = cssVar('--bg');
    const surfaceCol = cssVar('--surface');
    const lineCol = cssVar('--line');

    if (v === 'places' && !mapReady) {
      const polys: [number, number][][] = [
        [
          [61, 20], [65, 28], [69, 33], [68, 42], [70, 58], [71, 72], [72, 105], [68, 140],
          [55, 142], [44, 136], [43, 128], [48, 118], [49, 88], [46, 74], [42, 60], [41, 49],
          [43, 40], [45, 36], [46, 31], [45, 25], [48, 22], [54, 20],
        ],
        [[46.1, 33.5], [45.4, 32.5], [44.4, 33.8], [45.3, 36.5], [46.0, 35.0]],
        [[54.2, 142.5], [51.0, 143.5], [46.0, 143.5], [46.2, 141.8], [50.5, 142.0], [53.8, 142.0]],
      ];
      polys.forEach((poly) => {
        const d =
          poly
            .map(([lat, lon], i) => {
              const pt = fallbackGeo(lat, lon, w, h);
              return (i === 0 ? 'M' : 'L') + pt.x.toFixed(1) + ',' + pt.y.toFixed(1);
            })
            .join(' ') + ' Z';
        gBg.append('path').attr('d', d).attr('fill', diskCol).attr('stroke', diskStroke).attr('stroke-width', 1);
      });
      const seenPlaces = new Map<string, [number, number, string]>();
      props.data.persons.forEach((p) => {
        if (!hasMapPoint(p) || !p.place) return;
        const key = `${p.lat!.toFixed(1)},${p.lon!.toFixed(1)}`;
        if (!seenPlaces.has(key)) seenPlaces.set(key, [p.lat!, p.lon!, p.place]);
      });
      [...seenPlaces.values()].slice(0, 8).forEach(([lat, lon, lbl], idx) => {
        const pt = fallbackGeo(lat, lon, w, h);
        gBg
          .append('text')
          .attr('x', pt.x)
          .attr('y', pt.y + (idx % 2 === 0 ? -10 : 15))
          .attr('text-anchor', 'middle')
          .attr('font-size', 10.5)
          .attr('fill', mutedCol)
          .text(lbl);
      });
    }

    if (v === 'time') {
      const x0 = 36;
      const x1 = w - Math.min(215, Math.max(175, w * 0.24));
      const xScale = d3.scaleLinear().domain([timeMinYear(), maxYear()]).range([x0, x1]);
      const spanY = Math.max(20, maxYear() - timeMinYear());
      const stepT = spanY > 250 ? 50 : spanY > 100 ? 25 : 20;
      const firstTick = Math.ceil(timeMinYear() / stepT) * stepT;
      d3.range(firstTick, maxYear() + 1, stepT).forEach((yr) => {
        const x = xScale(yr);
        gBg.append('line').attr('x1', x).attr('y1', 18).attr('x2', x).attr('y2', h - 38).attr('stroke', ringCol).attr('stroke-width', 1);
        gBg.append('text').attr('x', x).attr('y', h - 18).attr('text-anchor', 'middle').attr('fill', mutedCol).attr('font-size', 11).text(yr);
      });

      const labelX = x1 + 14;
      const items = [...g.timelineCallouts]
        .filter((id) => pos[id]?.op && activeSet.has(id))
        .map((id) => ({ id, y: pos[id].y, xEnd: pos[id].xEnd ?? pos[id].x, p: g.byId[id] }))
        .sort((a, b) => a.y - b.y);
      let lastDrawnY = -999;
      items.forEach((it) => {
        if (it.y - lastDrawnY < 11.5) return;
        lastDrawnY = it.y;
        const y = it.y.toFixed(1);
        gLabels
          .append('line')
          .attr('x1', (it.xEnd + 5).toFixed(1))
          .attr('y1', y)
          .attr('x2', (labelX - 6).toFixed(1))
          .attr('y2', y)
          .attr('stroke', it.p.direct ? mutedCol : ringCol)
          .attr('stroke-opacity', it.p.direct ? 0.55 : 0.7)
          .attr('stroke-dasharray', it.p.confirmed ? '' : '2 2.5')
          .attr('stroke-width', it.p.direct ? 1.0 : 0.85);
        gLabels
          .append('text')
          .attr('x', labelX)
          .attr('y', (it.y + 3.5).toFixed(1))
          .attr('font-size', it.id === g.probandId ? 12 : 11)
          .attr('font-weight', it.p.direct ? 600 : 400)
          .attr('font-style', it.p.confirmed ? 'normal' : 'italic')
          .attr('fill', it.p.direct ? inkCol : mutedCol)
          .style('cursor', 'pointer')
          .text(it.p.name.split(' ').slice(0, 2).join(' '))
          .on('click', () => props.onOpenPerson(it.id));
      });
    } else if (v === 'family') {
      lastMeta.familyRows.forEach((row) => {
        gBg
          .append('line')
          .attr('x1', 24)
          .attr('y1', row.y)
          .attr('x2', w - 24)
          .attr('y2', row.y)
          .attr('stroke', ringCol)
          .attr('stroke-width', 0.85)
          .attr('stroke-dasharray', '2 4');
        gBg
          .append('text')
          .attr('x', 24)
          .attr('y', row.y - 5)
          .attr('font-size', 9.5)
          .attr('fill', ringTxt)
          .text(ROMANS[row.depth] || '');
      });

      const core = g.coreLineage;
      const famLabels = [
        core.fatherNode ? { id: core.fatherNode.id!, size: 16, dy: 24 } : null,
        core.motherNode ? { id: core.motherNode.id!, size: 16, dy: 24 } : null,
        ...core.allGps.map((n) => ({ id: n.id!, size: 12.5, dy: 20 })),
      ].filter(Boolean) as { id: string; size: number; dy: number }[];

      famLabels.forEach((cfg) => {
        const pt = pos[cfg.id];
        const p = g.byId[cfg.id];
        if (!pt || !p) return;
        const grp = gLabels
          .append('g')
          .attr('transform', `translate(${pt.x},${pt.y + cfg.dy})`)
          .style('cursor', 'pointer')
          .attr('opacity', activeSet.has(cfg.id) ? 1 : 0.15)
          .on('click', () => props.onOpenPerson(cfg.id));
        grp
          .append('text')
          .attr('text-anchor', 'middle')
          .attr('font-size', cfg.size)
          .attr('font-weight', 500)
          .attr('fill', inkCol)
          .attr('stroke', bgCol)
          .attr('stroke-width', 3.5)
          .attr('paint-order', 'stroke')
          .text(cfg.size <= 13 ? p.name.split(' ').slice(0, 2).join(' ') : p.name);
        if (p.lifespan) {
          grp.append('text').attr('y', 14).attr('text-anchor', 'middle').attr('font-size', 11).attr('fill', mutedCol).text(p.lifespan);
        }
      });
    } else if (v === 'tree') {
      const { R, cx, cy, ringRadii, islands, branchSectors } = lastMeta;
      const rimR = R + 12;

      gBg
        .append('circle')
        .attr('cx', cx)
        .attr('cy', cy)
        .attr('r', rimR)
        .attr('fill', diskCol)
        .attr('stroke', diskStroke)
        .attr('stroke-width', 1.15);

      const arcGen = d3.arc<{ a0: number; a1: number }>()
        .innerRadius((ringRadii[2] || R * 0.12) * 0.85)
        .outerRadius(rimR)
        .startAngle((d) => d.a0 + Math.PI / 2)
        .endAngle((d) => d.a1 + Math.PI / 2);

      branchSectors.forEach((sec) => {
        const dimmed = props.branchFilter && props.branchFilter !== sec.branch;
        const wedge = arcGen(sec);
        if (wedge) {
          gBg
            .append('path')
            .attr('transform', `translate(${cx},${cy})`)
            .attr('d', wedge)
            .attr('fill', branchColor(pal, sec.branch, dark))
            .attr('fill-opacity', dimmed ? 0.015 : dark ? 0.075 : 0.052)
            .style('pointer-events', 'none');
        }
      });

      ringRadii.slice(1).forEach((r, idx) => {
        const genIdx = idx + 1;
        gBg
          .append('circle')
          .attr('cx', cx)
          .attr('cy', cy)
          .attr('r', r)
          .attr('fill', 'none')
          .attr('stroke', ringCol)
          .attr('stroke-width', genIdx === 2 ? 1.0 : 0.82)
          .attr('stroke-dasharray', genIdx >= 7 ? '2.5 3.5' : '');
        if (genIdx >= 2 && ROMANS[genIdx]) {
          gBg
            .append('text')
            .attr('x', cx)
            .attr('y', cy - r + 9.5)
            .attr('text-anchor', 'middle')
            .attr('font-size', genIdx <= 3 ? 8.2 : 8.8)
            .attr('font-weight', genIdx >= 8 ? 500 : 400)
            .attr('fill', ringTxt)
            .attr('stroke', diskCol)
            .attr('stroke-width', 2.6)
            .attr('paint-order', 'stroke')
            .style('pointer-events', 'none')
            .text(ROMANS[genIdx]);
        }
      });

      const cornerSlots: [number, number, string][] = [
        [22, 24, 'start'],
        [22, h - 14, 'start'],
        [w - 20, 114, 'end'],
        [w - 20, h - 54, 'end'],
      ];
      pal.branchKeys.slice(0, 4).forEach((br, idx) => {
        const b = props.data.branches[br];
        if (!b) return;
        const txt = b.name.toUpperCase() + (b.sub ? ' · ' + b.sub.split('·')[0].trim().toUpperCase() : '');
        const [x, y, anc] = cornerSlots[idx];
        const dimmed = props.branchFilter && props.branchFilter !== br;
        gBg
          .append('text')
          .attr('x', x)
          .attr('y', y)
          .attr('text-anchor', anc)
          .attr('font-size', 9.5)
          .attr('font-weight', 600)
          .attr('letter-spacing', '0.06em')
          .attr('fill', branchColor(pal, br, dark))
          .attr('opacity', dimmed ? 0.25 : 0.84)
          .style('cursor', 'pointer')
          .text(txt)
          .on('click', () => props.onToggleBranch(br));
      });

      // Weighted collateral halos around ancestors who have siblings
      if (scope !== 'direct') {
        g.spineRoot.descendants().forEach((n) => {
          const nid = n.data.id;
          const pt = pos[nid];
          if (!pt || !pt.op || !activeSet.has(nid)) return;
          const sibs = g.getCollateralSibsOf(nid);
          if (!sibs.length) return;
          const extra = Math.min(8, sibs.length);
          const hw = pt.w + 4.4 + extra * 1.15;
          const hh = pt.h + 4.0 + extra * 0.7;
          const col = branchColor(pal, n.data.branch, dark);
          const soft = softBranchColor(pal, n.data.branch, dark);
          gHalos
            .append('rect')
            .attr('x', -hw / 2)
            .attr('y', -hh / 2)
            .attr('width', hw)
            .attr('height', hh)
            .attr('rx', hh / 2)
            .attr('transform', `translate(${pt.x.toFixed(1)},${pt.y.toFixed(1)}) rotate(${pt.rot.toFixed(1)})`)
            .attr('fill', soft)
            .attr('fill-opacity', dark ? 0.65 : 0.82)
            .attr('stroke', col)
            .attr('stroke-opacity', 0.55)
            .attr('stroke-width', 1.1)
            .style('cursor', 'pointer')
            .on('mouseenter', (ev: MouseEvent) => {
              showTooltip(ev, n.data);
              highlightChain(g.nodeById[nid] || null);
            })
            .on('mouseleave', () => {
              hideTooltip();
              highlightChain(null);
            })
            .on('click', () => props.onOpenPerson(nid));
        });
      }

      // External rim labels for outer spine leaves
      const rimCandidates: {
        id: string;
        p: SitePerson;
        pt: NodePos;
        side: 'left' | 'right';
        xOut: number;
        yOut: number;
        yFinal: number;
      }[] = [];

      g.spineRoot.descendants().forEach((n) => {
        if (n.depth < 3) return;
        const isLeaf = !n.children || n.children.length === 0;
        if (!isLeaf) return;
        const p = n.data;
        const pt = pos[p.id];
        if (!pt || !pt.op || pt.ang === undefined || !activeSet.has(p.id)) return;
        const cos = Math.cos(pt.ang);
        const sin = Math.sin(pt.ang);
        const side: 'left' | 'right' = cos >= 0 ? 'right' : 'left';
        const outR = rimR + 10;
        const xOut = cx + cos * outR;
        const yOut = cy + sin * outR;
        rimCandidates.push({ id: p.id, p, pt, side, xOut, yOut, yFinal: yOut });
      });

      const minGap = 15.5;
      (['left', 'right'] as const).forEach((side) => {
        const list = rimCandidates.filter((c) => c.side === side).sort((a, b) => a.yOut - b.yOut);
        if (!list.length) return;
        const minY = 26;
        const maxY = h - 30;
        for (let i = 1; i < list.length; i++) {
          if (list[i].yFinal < list[i - 1].yFinal + minGap) {
            list[i].yFinal = list[i - 1].yFinal + minGap;
          }
        }
        if (list[list.length - 1].yFinal > maxY) {
          list[list.length - 1].yFinal = maxY;
          for (let i = list.length - 2; i >= 0; i--) {
            if (list[i].yFinal > list[i + 1].yFinal - minGap) {
              list[i].yFinal = list[i + 1].yFinal - minGap;
            }
          }
        }
        if (list[0].yFinal < minY) list[0].yFinal = minY;

        list.forEach((c) => {
          lastMeta.rimLabeledIds.add(c.id);
          const lblX = side === 'right' ? c.xOut + 10 : c.xOut - 10;
          gLabels
            .append('path')
            .attr('d', `M${c.pt.x.toFixed(1)},${c.pt.y.toFixed(1)} L${c.xOut.toFixed(1)},${c.yFinal.toFixed(1)} L${lblX.toFixed(1)},${c.yFinal.toFixed(1)}`)
            .attr('fill', 'none')
            .attr('stroke', c.p.confirmed ? ringCol : mutedCol)
            .attr('stroke-width', 0.85)
            .attr('stroke-dasharray', '2 2.5')
            .attr('stroke-opacity', 0.72);
          gLabels
            .append('text')
            .attr('x', side === 'right' ? lblX + 4 : lblX - 4)
            .attr('y', c.yFinal + 3.4)
            .attr('text-anchor', side === 'right' ? 'start' : 'end')
            .attr('font-size', 10.5)
            .attr('font-weight', c.p.direct ? 500 : 400)
            .attr('font-style', c.p.confirmed ? 'normal' : 'italic')
            .attr('fill', c.p.confirmed ? inkCol : mutedCol)
            .style('cursor', 'pointer')
            .text(shortRimName(c.p))
            .on('click', () => props.onOpenPerson(c.id));
        });
      });

      // Islands (godparents & in-laws)
      islands.forEach((isl) => {
        gBg
          .append('rect')
          .attr('x', isl.x)
          .attr('y', isl.y)
          .attr('width', isl.w)
          .attr('height', isl.h)
          .attr('rx', 10)
          .attr('fill', surfaceCol)
          .attr('fill-opacity', 0.92)
          .attr('stroke', lineCol)
          .attr('stroke-width', 1)
          .attr('stroke-dasharray', '3 3');
        gBg
          .append('text')
          .attr('x', isl.x + 11)
          .attr('y', isl.y + 16)
          .attr('font-size', 10.5)
          .attr('font-weight', 600)
          .attr('fill', inkCol)
          .text(isl.title);
        gBg
          .append('text')
          .attr('x', isl.x + 11)
          .attr('y', isl.y + 28)
          .attr('font-size', 9.2)
          .attr('fill', mutedCol)
          .text(isl.sub);
        isl.members.forEach((m) => {
          const mp = pos[m.id];
          if (!mp) return;
          gLabels
            .append('text')
            .attr('x', mp.x)
            .attr('y', mp.y + 15)
            .attr('text-anchor', 'middle')
            .attr('font-size', 8.5)
            .attr('fill', mutedCol)
            .style('cursor', 'pointer')
            .text(shortInitialName(m))
            .on('click', () => props.onOpenPerson(m.id));
        });
      });
    }

    const linkDash = (l: d3.HierarchyLink<SitePerson>) => {
      const t = l.target.data;
      if (isNonBlood(t)) return '3 3';
      return t.treeDashed ? '4 3.2' : 'none';
    };
    const linkStroke = (l: d3.HierarchyLink<SitePerson>) => {
      const t = l.target.data;
      if (isNonBlood(t)) return neutralStroke(dark);
      return branchColor(pal, t.branch, dark);
    };
    const linkWidth = (l: d3.HierarchyLink<SitePerson>) => {
      const t = l.target.data;
      if (v === 'time') return 0.9;
      if (v === 'places') return 1.15;
      if (isNonBlood(t)) return 1.05;
      if (t.kinship === 'sibling') return 1.0;
      return spineStrokeW(l.target.depth, t.direct, t.treeDashed);
    };
    const nodeTransform = (n: d3.HierarchyNode<SitePerson>) => {
      const pt = pos[n.id!] || { x: w / 2, y: h / 2, rot: 0 };
      return `translate(${pt.x.toFixed(1)},${pt.y.toFixed(1)}) rotate(${pt.rot.toFixed(1)})`;
    };

    // Set non-interpolatable dash patterns & pointer-events immediately to prevent SVG raster artifacts
    linkSel
      .attr('stroke-dasharray', linkDash)
      .style('visibility', (l) =>
        linkBaseOpacity(l, v, activeSet, pos) > 0 || animate ? 'visible' : 'hidden'
      );

    nodeSel
      .attr('stroke-dasharray', (n) => (n.data.confirmed ? 'none' : '2.2 1.8'))
      .style('pointer-events', (n) => (nodeBaseOpacity(n, activeSet, pos) > 0 ? 'all' : 'none'))
      .style('visibility', (n) =>
        nodeBaseOpacity(n, activeSet, pos) > 0 || animate ? 'visible' : 'hidden'
      );

    if (animate) {
      // Reveal halos and labels only once the nodes flying towards them are about to land
      [gHalos, gLabels].forEach((layer) =>
        layer.attr('opacity', 0).transition().delay(360).duration(200).attr('opacity', 1)
      );

      linkSel
        .transition()
        .duration(520)
        .ease(d3.easeCubicInOut)
        .attr('d', (l) => linkPath(l, pos, v))
        .attr('stroke', linkStroke)
        .attr('stroke-width', linkWidth)
        .attr('stroke-opacity', (l) => linkBaseOpacity(l, v, activeSet, pos))
        .on('end', function (l) {
          if (linkBaseOpacity(l, v, activeSet, currentPos) <= 0) {
            d3.select(this).style('visibility', 'hidden');
          }
        });

      nodeSel
        .transition()
        .duration(520)
        .ease(d3.easeCubicInOut)
        .attr('x', (n) => -(pos[n.id!]?.w ?? 0) / 2)
        .attr('y', (n) => -(pos[n.id!]?.h ?? 0) / 2)
        .attr('width', (n) => pos[n.id!]?.w ?? 0)
        .attr('height', (n) => pos[n.id!]?.h ?? 0)
        .attr('rx', (n) => pos[n.id!]?.rx ?? 3)
        .attr('transform', nodeTransform)
        .attr('fill', (n) => nodeFill(pal, n.data, dark))
        .attr('stroke', (n) => nodeStroke(pal, n.data, dark))
        .attr('stroke-width', (n) => nodeStrokeW(n.data))
        .attr('opacity', (n) => nodeBaseOpacity(n, activeSet, pos))
        .on('end', function (n) {
          if (nodeBaseOpacity(n, activeSet, currentPos) <= 0) {
            d3.select(this).style('visibility', 'hidden');
          }
        });
    } else {
      linkSel
        .attr('d', (l) => linkPath(l, pos, v))
        .attr('stroke', linkStroke)
        .attr('stroke-width', linkWidth)
        .attr('stroke-opacity', (l) => linkBaseOpacity(l, v, activeSet, pos))
        .style('visibility', (l) => (linkBaseOpacity(l, v, activeSet, pos) > 0 ? 'visible' : 'hidden'));

      nodeSel
        .attr('x', (n) => -(pos[n.id!]?.w ?? 0) / 2)
        .attr('y', (n) => -(pos[n.id!]?.h ?? 0) / 2)
        .attr('width', (n) => pos[n.id!]?.w ?? 0)
        .attr('height', (n) => pos[n.id!]?.h ?? 0)
        .attr('rx', (n) => pos[n.id!]?.rx ?? 3)
        .attr('transform', nodeTransform)
        .attr('fill', (n) => nodeFill(pal, n.data, dark))
        .attr('stroke', (n) => nodeStroke(pal, n.data, dark))
        .attr('stroke-width', (n) => nodeStrokeW(n.data))
        .attr('opacity', (n) => nodeBaseOpacity(n, activeSet, pos))
        .style('visibility', (n) => (nodeBaseOpacity(n, activeSet, pos) > 0 ? 'visible' : 'hidden'));
    }

    if (v === 'places') {
      renderSparkline();
    }
  };

  onMount(() => {
    const svg = d3.select(svgEl!);
    gViewport = svg.append('g').attr('class', 'viewport');
    gBg = gViewport.append('g').attr('class', 'layer-bg');
    gLinks = gViewport.append('g').attr('class', 'layer-links');
    gHalos = gViewport.append('g').attr('class', 'layer-halos');
    gNodes = gViewport.append('g').attr('class', 'layer-nodes');
    gLabels = gViewport.append('g').attr('class', 'layer-labels');

    zoomBehavior = d3
      .zoom<SVGSVGElement, unknown>()
      .scaleExtent([0.55, 4.2])
      .filter((ev) => {
        if (props.view !== 'tree') return false;
        return !ev.ctrlKey && ev.button !== 2;
      })
      .on('zoom', (ev) => {
        gViewport.attr('transform', ev.transform.toString());
        setZoomK(ev.transform.k);
      });
    svg.call(zoomBehavior);

    const links = props.graph.root.links();
    linkSel = gLinks
      .selectAll<SVGPathElement, d3.HierarchyLink<SitePerson>>('path')
      .data(links)
      .join('path')
      .attr('fill', 'none')
      .attr('stroke-linecap', 'round');

    const nodes = props.graph.root.descendants();
    nodeSel = gNodes
      .selectAll<SVGRectElement, d3.HierarchyNode<SitePerson>>('rect')
      .data(nodes, (d) => d.id!)
      .join('rect')
      .style('cursor', 'pointer')
      .on('mouseenter', (ev: MouseEvent, d) => {
        showTooltip(ev, d.data);
        highlightChain(d);
      })
      .on('mouseleave', () => {
        hideTooltip();
        highlightChain(null);
      })
      .on('click', (_ev, d) => props.onOpenPerson(d.id!));

    props.onControlsReady?.({
      flyToPerson: (pid: string) => {
        const p = props.graph.byId[pid];
        if (!p || !hasMapPoint(p)) return;
        initMap();
        if (mapInstance) {
          setTimeout(() => mapInstance?.flyTo({ center: [p.lon!, p.lat!], zoom: 7.5, duration: 900 }), 150);
        }
      },
      zoomBy: (factor: number) => {
        if (svgEl) d3.select(svgEl).transition().duration(240).call(zoomBehavior.scaleBy, factor);
      },
      resetZoom: () => {
        if (svgEl) d3.select(svgEl).transition().duration(260).call(zoomBehavior.transform, d3.zoomIdentity);
      },
    });

    const onResize = () => renderView(false);
    window.addEventListener('resize', onResize);
    onCleanup(() => {
      window.removeEventListener('resize', onResize);
      stopPlay();
      mapInstance?.remove();
    });
  });

  createEffect(() => {
    const v = props.view;
    // Track reactive dependencies explicitly
    void props.dark;
    void props.group;
    void props.treeScope;
    void props.branchFilter;
    void placeYear();

    const changedView = prevView !== null && prevView !== v;
    prevView = v;

    if (v !== 'places') stopPlay();
    if (v === 'places') {
      initMap();
      if (mapEl) mapEl.classList.add('show');
      if (mapReady && svgEl) svgEl.classList.add('pass-through');
    } else {
      if (mapEl) mapEl.classList.remove('show');
      if (svgEl) svgEl.classList.remove('pass-through');
    }
    if (v !== 'tree' && svgEl && zoomBehavior) {
      d3.select(svgEl).call(zoomBehavior.transform, d3.zoomIdentity);
      setZoomK(1);
    }

    renderView(changedView);
  });

  const handleSparkPointer = (ev: PointerEvent) => {
    if (!sparkEl) return;
    const rect = sparkEl.getBoundingClientRect();
    const t = Math.max(0, Math.min(1, (ev.clientX - rect.left) / Math.max(1, rect.width)));
    const yr = Math.round(minYear() + t * (maxYear() - minYear()));
    stopPlay();
    setPlaceYear(yr);
  };

  let scrubbing = false;

  const heroSub = () => {
    if (props.data.meta.subtitle) return props.data.meta.subtitle;
    const prob = props.graph.byId[props.graph.probandId];
    const parts: string[] = [];
    if (prob?.lifespan) parts.push(prob.lifespan);
    if (props.data.meta.maxGen) parts.push(`${props.data.meta.maxGen} пок.`);
    parts.push(`${minYear()}–${maxYear()}`);
    return parts.join(' · ');
  };

  return (
    <div id="stage-wrap" ref={wrapEl}>
      <div id="map" ref={mapEl} />
      <svg id="stage" ref={svgEl} />

      <div id="tree-mode-bar" classList={{ hidden: props.view !== 'tree' }}>
        <button
          id="tm-direct"
          classList={{ active: effectiveTreeScope() === 'direct' }}
          onClick={() => props.onSetTreeScope('direct')}
        >
          Только прямые · {props.data.counts.direct}
        </button>
        <button
          id="tm-blood"
          classList={{ active: effectiveTreeScope() === 'blood' }}
          onClick={() => props.onSetTreeScope('blood')}
        >
          Кровный род · {props.data.counts.blood}
        </button>
        <button
          id="tm-all"
          classList={{ active: effectiveTreeScope() === 'all' }}
          onClick={() => props.onSetTreeScope('all')}
        >
          + Свойственники и крёстные · {props.data.counts.total}
        </button>
      </div>

      <div id="tree-controls" classList={{ hidden: props.view !== 'tree' }}>
        <button
          onClick={() => svgEl && d3.select(svgEl).transition().duration(240).call(zoomBehavior.scaleBy, 0.76)}
          title="Отдалить"
        >
          −
        </button>
        <button
          id="tc-zoom-reset"
          onClick={() => svgEl && d3.select(svgEl).transition().duration(260).call(zoomBehavior.transform, d3.zoomIdentity)}
          title="Сбросить масштаб"
        >
          {Math.round(zoomK() * 100)}%
        </button>
        <button
          onClick={() => svgEl && d3.select(svgEl).transition().duration(240).call(zoomBehavior.scaleBy, 1.32)}
          title="Приблизить"
        >
          +
        </button>
      </div>

      <div id="family-hero" classList={{ hidden: props.view !== 'family' }}>
        <h1 id="hero-name">{props.data.meta.probandName}</h1>
        <div class="sub" id="hero-sub">
          {heroSub()}
        </div>
        <div class="bio" id="hero-bio">
          {props.data.meta.bio}
        </div>
        <div class="act">
          <button onClick={() => props.onOpenPerson(props.graph.probandId)}>История и документы</button>
          <button
            id="direct-toggle-btn"
            onClick={() => props.onSetGroup(props.group === 'direct' ? 'all' : 'direct')}
          >
            {props.group === 'direct'
              ? `Показать всех ${props.data.counts.total} персон`
              : 'Показать только прямых предков'}
          </button>
        </div>
      </div>

      <div id="places-bar" classList={{ hidden: props.view !== 'places' }}>
        <div class="play-cluster">
          <button id="play-btn" class="play-btn" onClick={togglePlay}>
            {playing() ? '⏸' : '▶'}
          </button>
          <div class="play-text">
            <strong>Воспроизвести годы</strong>
            <span>
              с {minYear()} по <b id="play-year">{placeYear()}</b> г.
            </span>
          </div>
        </div>
        <div class="spark-wrap">
          <svg
            id="sparkline"
            ref={sparkEl}
            onPointerDown={(e) => {
              scrubbing = true;
              handleSparkPointer(e);
            }}
            onPointerMove={(e) => {
              if (scrubbing) handleSparkPointer(e);
            }}
            onPointerUp={() => {
              scrubbing = false;
            }}
            onPointerLeave={() => {
              scrubbing = false;
            }}
          />
        </div>
      </div>

      <div id="tooltip" ref={tooltipEl} />
    </div>
  );
}
