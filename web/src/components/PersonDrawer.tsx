import { For, Show, createMemo } from 'solid-js';
import type { SiteData, SitePerson } from '../types';
import type { ArchiveGraph } from '../graph';
import { hasMapPoint } from '../graph';
import {
  branchColor,
  isNonBlood,
  kinshipBadgeText,
  neutralStroke,
  softBranchColor,
  type ThemePalette,
} from '../colors';

interface PersonDrawerProps {
  data: SiteData;
  graph: ArchiveGraph;
  palette: ThemePalette;
  dark: boolean;
  personId: string | null;
  onClose: () => void;
  onOpenPerson: (id: string) => void;
  onShowOnTree: (id: string) => void;
  onShowTimeline: () => void;
  onFlyToPerson: (id: string) => void;
  onOpenLightbox: (src: string, caption: string) => void;
}

export function PersonDrawer(props: PersonDrawerProps) {
  const person = createMemo<SitePerson | null>(() => {
    if (!props.personId) return null;
    return props.graph.byId[props.personId] ?? null;
  });

  const kinshipLists = createMemo(() => {
    const p = person();
    if (!p) return { sibGroup: [] as string[], children: [] as string[], totalExtra: 0 };
    const pid = p.id;
    const g = props.graph;

    const fullSibs = new Set<string>(g.siblingsOf[pid] || []);
    (g.sameRingSibsByAnchor[pid] || []).forEach((s) => fullSibs.add(s.id));
    if (p.sibMode === 'sameRing' && p.treeParent && g.byId[p.treeParent]) {
      fullSibs.add(p.treeParent);
      (g.sameRingSibsByAnchor[p.treeParent] || []).forEach((s) => {
        if (s.id !== pid) fullSibs.add(s.id);
      });
    }
    fullSibs.delete(pid);

    const fullChildren = new Set<string>(g.childrenOf[pid] || []);
    (g.inwardSibsByParent[pid] || []).forEach((s) => fullChildren.add(s.id));
    (g.nestedSibsByParent[pid] || []).forEach((s) => fullChildren.add(s.id));
    fullChildren.delete(pid);

    const byBirth = (a: string, b: string) => (g.byId[a]?.birth ?? 9999) - (g.byId[b]?.birth ?? 9999);
    const sibGroup = fullSibs.size > 0 ? [pid, ...fullSibs].sort(byBirth) : [];
    const children = [...fullChildren].sort(byBirth);
    return { sibGroup, children, totalExtra: fullSibs.size + fullChildren.size };
  });

  const renderKinChip = (id: string, isSelf: boolean) => {
    const x = props.graph.byId[id];
    if (!x) return null;
    const dotCol = isSelf
      ? 'currentColor'
      : x.direct
        ? branchColor(props.palette, x.branch, props.dark)
        : softBranchColor(props.palette, x.branch, props.dark);
    const dotBorder = isSelf ? 'currentColor' : branchColor(props.palette, x.branch, props.dark);
    const yr = x.birth ? (x.death ? `${x.birth}–${x.death}` : `${x.birth}`) : '';
    const shortN = x.name.replace(/\s*\([^)]*\)/g, '').trim();

    return (
      <div class="pi-rel-row" classList={{ 'is-self': isSelf }} onClick={() => props.onOpenPerson(id)}>
        <span class="pk-main">
          <span class="pi-rel-dot" style={{ background: dotCol, border: `1px solid ${dotBorder}` }} />
          <span>{shortN}</span>
        </span>
        <Show when={yr}>
          <span class="pk-yr">{yr}</span>
        </Show>
      </div>
    );
  };

  return (
    <aside id="drawer-person" class="drawer" classList={{ open: person() !== null }}>
      <Show when={person()}>
        {(p) => {
          const br = () => props.data.branches[p().branch];
          const brCol = () =>
            isNonBlood(p()) ? neutralStroke(props.dark) : branchColor(props.palette, p().branch, props.dark);
          const parents = () => props.graph.parentsOf[p().id] || [];
          const spouses = () => props.graph.spousesOf[p().id] || [];

          return (
            <>
              <div class="drawer-head">
                <div>
                  <h3 id="pi-name">{p().name}</h3>
                  <div class="sub" id="pi-sub">
                    {[p().lifespan, p().place].filter(Boolean).join(' · ')}
                  </div>
                </div>
                <button class="close-btn" onClick={props.onClose} title="Закрыть">
                  ×
                </button>
              </div>
              <div class="drawer-body" id="pi-body">
                <Show when={p().portrait}>
                  {(src) => (
                    <img
                      class="pi-portrait"
                      src={src()}
                      alt={p().name}
                      onClick={() => props.onOpenLightbox(src(), p().full_label)}
                    />
                  )}
                </Show>

                <div class="pi-tags">
                  <Show when={br() && !isNonBlood(p())}>
                    <span
                      class="pi-tag"
                      style={{ color: brCol(), 'border-color': brCol(), background: 'var(--surface)' }}
                    >
                      {br()!.name}
                    </span>
                  </Show>
                  <span class="pi-tag">{kinshipBadgeText(p())}</span>
                  <span class="pi-tag">{p().id}</span>
                </div>

                <Show when={p().relLabel}>
                  <div class="pi-kv">
                    <b>Степень родства</b>
                    {p().relLabel}
                  </div>
                </Show>

                <div class="pi-btns">
                  <button onClick={() => props.onShowOnTree(p().id)}>На радиальном древе</button>
                  <button onClick={props.onShowTimeline} disabled={p().birth == null}>
                    На линии времени
                  </button>
                  <button onClick={() => props.onFlyToPerson(p().id)} disabled={!hasMapPoint(p())}>
                    Показать на карте
                  </button>
                </div>

                <Show when={kinshipLists().totalExtra > 0}>
                  <div class="pi-kin-card">
                    <div class="pk-head">
                      <span>Семья и боковая ветвь</span>
                      <span>+{kinshipLists().totalExtra}</span>
                    </div>
                    <Show when={kinshipLists().sibGroup.length > 0}>
                      <div class="pk-sub">
                        Это поколение · братья и сёстры ({kinshipLists().sibGroup.length})
                      </div>
                      <div>
                        <For each={kinshipLists().sibGroup}>{(id) => renderKinChip(id, id === p().id)}</For>
                      </div>
                    </Show>
                    <Show when={kinshipLists().children.length > 0}>
                      <div class="pk-sub">Дети ({kinshipLists().children.length})</div>
                      <div>
                        <For each={kinshipLists().children}>{(id) => renderKinChip(id, false)}</For>
                      </div>
                    </Show>
                  </div>
                </Show>

                <Show when={p().orig_name && p().orig_name !== p().name}>
                  <div class="pi-kv">
                    <b>В первоисточниках</b>
                    {p().orig_name}
                  </div>
                </Show>
                <Show when={p().birth_text}>
                  <div class="pi-kv">
                    <b>Рождение</b>
                    {p().birth_text}
                  </div>
                </Show>
                <Show when={p().death_text}>
                  <div class="pi-kv">
                    <b>Смерть</b>
                    {p().death_text}
                  </div>
                </Show>
                <Show when={p().places_full}>
                  <div class="pi-kv">
                    <b>Места</b>
                    {p().places_full}
                  </div>
                </Show>
                <Show when={p().occupation}>
                  <div class="pi-kv">
                    <b>Сословие / занятия</b>
                    {p().occupation}
                  </div>
                </Show>
                <Show when={p().notes}>
                  <div class="pi-kv">
                    <b>Архивная сводка</b>
                    {p().notes}
                  </div>
                </Show>

                <Show when={parents().length > 0}>
                  <div class="pi-kv">
                    <b>Родители</b>
                    <div>
                      <For each={parents()}>
                        {(id) => (
                          <Show when={props.graph.byId[id]}>
                            {(rel) => (
                              <span class="pi-rel" onClick={() => props.onOpenPerson(id)}>
                                {rel().name}
                              </span>
                            )}
                          </Show>
                        )}
                      </For>
                    </div>
                  </div>
                </Show>

                <Show when={spouses().length > 0}>
                  <div class="pi-kv">
                    <b>Супруги</b>
                    <div>
                      <For each={spouses()}>
                        {(id) => (
                          <Show when={props.graph.byId[id]}>
                            {(rel) => (
                              <span class="pi-rel" onClick={() => props.onOpenPerson(id)}>
                                {rel().name}
                              </span>
                            )}
                          </Show>
                        )}
                      </For>
                    </div>
                  </div>
                </Show>

                <Show when={p().artifacts.length > 0}>
                  <div class="pi-kv">
                    <b>Документы ({p().artifacts.length})</b>
                    <For each={p().artifacts}>
                      {(a) => (
                        <div class="pi-art">
                          <strong>[{a.id}]</strong> {a.title}
                          <Show when={a.ref}>
                            <div style={{ color: 'var(--muted)', 'margin-top': '2px' }}>{a.ref}</div>
                          </Show>
                          <Show when={a.img}>
                            {(imgSrc) => (
                              <img
                                src={imgSrc()}
                                alt={a.title}
                                onClick={() => props.onOpenLightbox(imgSrc(), `[${a.id}] ${a.title}`)}
                              />
                            )}
                          </Show>
                          <Show when={!a.img && a.scan_hidden}>
                            <div class="pi-scan-hidden">Скан скрыт в публичной версии (ToS архива)</div>
                          </Show>
                          <Show when={a.url && /^https?:\/\//.test(a.url)}>
                            <a class="pi-art-link" href={a.url} target="_blank" rel="noopener">
                              Первоисточник ↗
                            </a>
                          </Show>
                        </div>
                      )}
                    </For>
                  </div>
                </Show>
              </div>
            </>
          );
        }}
      </Show>
    </aside>
  );
}
