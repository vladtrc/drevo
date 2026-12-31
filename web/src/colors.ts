import type { BranchConfig, SitePerson } from './types';

const DEFAULT_PALETTE = ['#385a8a', '#b87429', '#3c7250', '#7a496b', '#4d7c8a', '#9c524b'];

function hexToRgb(hex: string): [number, number, number] {
  const clean = String(hex || '#5b6c88').replace('#', '').trim();
  const full = clean.length === 3
    ? clean.split('').map((c) => c + c).join('')
    : clean.padEnd(6, '8').slice(0, 6);
  const n = parseInt(full, 16);
  return [(n >> 16) & 255, (n >> 8) & 255, n & 255];
}

function mixHex(hexA: string, hexB: string, t: number): string {
  const a = hexToRgb(hexA);
  const b = hexToRgb(hexB);
  const c = a.map((v, i) => Math.round(v + (b[i] - v) * t));
  return '#' + c.map((v) => Math.max(0, Math.min(255, v)).toString(16).padStart(2, '0')).join('');
}

export interface ThemePalette {
  light: Record<string, string>;
  lightSoft: Record<string, string>;
  dark: Record<string, string>;
  darkSoft: Record<string, string>;
  branchKeys: string[];
}

export function buildPalette(branches: Record<string, BranchConfig>, branchOrder: string[]): ThemePalette {
  const keys = branchOrder.length ? branchOrder : Object.keys(branches);
  const light: Record<string, string> = { proband: '#1d1c19' };
  const lightSoft: Record<string, string> = { proband: '#d4d0c7' };
  const dark: Record<string, string> = { proband: '#ece9e1' };
  const darkSoft: Record<string, string> = { proband: '#2b2d34' };

  keys.forEach((k, idx) => {
    const base = branches[k]?.color || DEFAULT_PALETTE[idx % DEFAULT_PALETTE.length];
    light[k] = base;
    lightSoft[k] = mixHex(base, '#f8f6f1', 0.72);
    dark[k] = mixHex(base, '#ffffff', 0.34);
    darkSoft[k] = mixHex(base, '#16171a', 0.70);
  });

  return { light, lightSoft, dark, darkSoft, branchKeys: keys };
}

export function branchColor(pal: ThemePalette, br: string, dark: boolean): string {
  const m = dark ? pal.dark : pal.light;
  return m[br] || (dark ? '#9aa0ac' : '#555555');
}

export function softBranchColor(pal: ThemePalette, br: string, dark: boolean): string {
  const m = dark ? pal.darkSoft : pal.lightSoft;
  return m[br] || (dark ? '#2b2d34' : '#dddddd');
}

export function neutralStroke(dark: boolean): string {
  return dark ? '#7d828d' : '#6e737b';
}

export function neutralFill(dark: boolean): string {
  return dark ? '#262930' : '#e6e8ec';
}

export function isNonBlood(p: SitePerson): boolean {
  return p.kinship === 'inlaw' || p.kinship === 'godparent';
}

export function isSpine(p: SitePerson): boolean {
  return p.kinship === 'direct' || p.kinship === 'ancestor_hyp';
}

export function cssVar(name: string): string {
  return getComputedStyle(document.documentElement).getPropertyValue(name).trim();
}

export function nodeFill(pal: ThemePalette, p: SitePerson, dark: boolean): string {
  if (isNonBlood(p)) return p.confirmed ? neutralFill(dark) : cssVar('--bg');
  if (!p.confirmed) return cssVar('--bg');
  if (p.direct) return branchColor(pal, p.branch, dark);
  return softBranchColor(pal, p.branch, dark);
}

export function nodeStroke(pal: ThemePalette, p: SitePerson, dark: boolean): string {
  if (isNonBlood(p)) return neutralStroke(dark);
  if (!p.confirmed) return branchColor(pal, p.branch, dark);
  if (p.direct) return cssVar('--bg');
  return branchColor(pal, p.branch, dark);
}

export function nodeStrokeW(p: SitePerson): number {
  if (isNonBlood(p)) return 1.3;
  if (!p.confirmed) return 1.5;
  if (p.direct) return 1.45;
  return 1.5;
}

export function kinshipBadgeText(p: SitePerson): string {
  if (p.kinship === 'direct') return 'Прямой предок';
  if (p.kinship === 'sibling') return 'Брат / сестра';
  if (p.kinship === 'ancestor_hyp') return 'Гипотеза / кандидат';
  if (p.kinship === 'godparent') return 'Восприемник (крёстный)';
  return 'Свойственник';
}
