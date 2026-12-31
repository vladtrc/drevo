import { For, Show, createEffect, createMemo, createSignal, onCleanup, onMount } from 'solid-js';
import type { DrawerMode, SiteData, TreeScope, ViewMode } from './types';
import {
  branchColor,
  buildPalette,
  neutralFill,
  neutralStroke,
  softBranchColor,
} from './colors';
import { buildArchiveGraph } from './graph';
import { StageCanvas, type StageControlsHandle } from './components/StageCanvas';
import { RecordsView } from './components/RecordsView';
import { PersonDrawer } from './components/PersonDrawer';
import { GroupsDrawer } from './components/GroupsDrawer';
import { SearchDrawer } from './components/SearchDrawer';
import { Lightbox } from './components/Lightbox';

export default function App() {
  const [data, setData] = createSignal<SiteData | null>(window.__DREVO_DATA__ ?? null);
  const [error, setError] = createSignal<string | null>(null);

  const [view, setView] = createSignal<ViewMode>('family');
  const [group, setGroup] = createSignal<string>('all');
  const [treeScope, setTreeScope] = createSignal<TreeScope>('blood');
  const [branchFilter, setBranchFilter] = createSignal<string | null>(null);
  const [selectedPerson, setSelectedPerson] = createSignal<string | null>(null);
  const [drawer, setDrawer] = createSignal<DrawerMode>(null);
  const [lightbox, setLightbox] = createSignal<{ src: string; cap: string } | null>(null);
  const [dark, setDark] = createSignal<boolean>(false);

  let stageControls: StageControlsHandle | null = null;

  const palette = createMemo(() => {
    const d = data();
    return buildPalette(d?.branches ?? {}, d?.branchOrder ?? []);
  });

  const graph = createMemo(() => {
    const d = data();
    return d && d.persons.length > 0 ? buildArchiveGraph(d) : null;
  });

  // Apply stored theme + hash routing + fetch /api/archive when running via `drevo serve`
  onMount(() => {
    try {
      if (localStorage.getItem('drevo-theme') === 'dark') {
        setDark(true);
      }
    } catch {
      // ignore storage errors on file://
    }

    const applyHash = (d: SiteData) => {
      const h = location.hash.replace(/^#/, '');
      if (h.startsWith('tree:')) {
        setView('tree');
        const pid = h.slice(5);
        if (d.persons.some((p) => p.id === pid)) setSelectedPerson(pid);
      } else if (h === 'tree-all') {
        setView('tree');
        setTreeScope('all');
      } else if (h === 'tree-direct') {
        setView('tree');
        setTreeScope('direct');
        setGroup('direct');
      } else if (h === 'family' || h === 'tree' || h === 'time' || h === 'places' || h === 'records') {
        setView(h);
      }
    };

    const existing = data();
    if (existing) {
      applyHash(existing);
    } else {
      fetch('/api/archive')
        .then((r) => {
          if (!r.ok) throw new Error(`HTTP ${r.status}`);
          return r.json() as Promise<SiteData>;
        })
        .then((d) => {
          setData(d);
          applyHash(d);
        })
        .catch((err) => setError(`Не удалось загрузить архив: ${String(err)}`));
    }

    const onKey = (ev: KeyboardEvent) => {
      if (ev.key === 'Escape') {
        setLightbox(null);
        setDrawer(null);
        setSelectedPerson(null);
      }
    };
    window.addEventListener('keydown', onKey);
    onCleanup(() => window.removeEventListener('keydown', onKey));
  });

  createEffect(() => {
    if (dark()) {
      document.documentElement.dataset.theme = 'dark';
    } else {
      delete document.documentElement.dataset.theme;
    }
    const pal = palette();
    if (pal.branchKeys.length) {
      document.documentElement.style.setProperty(
        '--accent',
        branchColor(pal, pal.branchKeys[0], dark())
      );
    }
  });

  createEffect(() => {
    const d = data();
    if (d) {
      document.title = d.meta.title || 'Drevo — Семейный архив';
    }
  });

  const toggleTheme = () => {
    const next = !dark();
    setDark(next);
    try {
      localStorage.setItem('drevo-theme', next ? 'dark' : 'light');
    } catch {
      // ignore
    }
  };

  const resetHome = () => {
    setGroup('all');
    setBranchFilter(null);
    setDrawer(null);
    setSelectedPerson(null);
    setView('family');
  };

  const toggleDrawer = (which: 'groups' | 'search') => {
    setSelectedPerson(null);
    setDrawer((cur) => (cur === which ? null : which));
  };

  const openPerson = (id: string) => {
    setDrawer(null);
    setSelectedPerson(id);
  };

  const toggleBranch = (br: string) => {
    setBranchFilter((cur) => (cur === br ? null : br));
  };

  const handleSetGroup = (gid: string) => {
    setGroup(gid);
    if (gid === 'direct') setTreeScope('direct');
    else if (treeScope() === 'direct') setTreeScope('blood');
    setDrawer(null);
  };

  const handleSetTreeScope = (sc: TreeScope) => {
    setTreeScope(sc);
    if (sc === 'direct') setGroup('direct');
    else if (group() === 'direct') setGroup('all');
  };

  const activeGroupTitle = createMemo(() => {
    const d = data();
    const g = group();
    if (!d || g === 'all') return '';
    return d.groups.find((x) => x.id === g)?.title || g;
  });

  const footerHint = createMemo(() => {
    const d = data();
    if (!d) return '';
    const v = view();
    if (v === 'family')
      return `Единая шкала поколений с ${d.meta.minYear} г. · кружки — братья и сёстры · кликните любой узел`;
    if (v === 'tree')
      return treeScope() === 'all'
        ? 'Компактный центр · все имена вынесены наружу · наведите на любой узел'
        : 'Компактный центр · радиальное древо поколений · кликните узел для досье';
    if (v === 'time')
      return `Каждая полоса — годы жизни (${d.meta.minYear}–${d.meta.maxYear}) · скобки соединяют родителей и детей`;
    if (v === 'places')
      return 'Живая карта OpenFreeMap · зумируйте карту или нажмите ▶ для анимации миграций по годам';
    return 'Кликните любой скан для просмотра в полном разрешении';
  });

  return (
    <Show
      when={data() && graph()}
      fallback={
        <div class="loading-screen">
          {error() || 'Загрузка семейного архива…'}
        </div>
      }
    >
      {(gAccessor) => {
        const d = () => data()!;
        const g = () => gAccessor();
        const pal = () => palette();
        const firstBr = () => pal().branchKeys[0] || 'proband';
        const sampleCol = () => branchColor(pal(), firstBr(), dark());
        const sampleSoft = () => softBranchColor(pal(), firstBr(), dark());
        const showNonBloodLegend = () => view() !== 'tree' || treeScope() === 'all';

        return (
          <>
            <header>
              <div class="brand" onClick={resetHome}>
                <span id="brand-title">{d().meta.title}</span>
                <Show when={activeGroupTitle()}>
                  <span
                    id="group-badge"
                    class="badge show"
                    onClick={(e) => {
                      e.stopPropagation();
                      handleSetGroup('all');
                    }}
                  >
                    {activeGroupTitle()} ×
                  </span>
                </Show>
              </div>
              <nav>
                <button classList={{ active: view() === 'family' }} onClick={() => setView('family')}>
                  Семья
                </button>
                <button classList={{ active: view() === 'tree' }} onClick={() => setView('tree')}>
                  Древо
                </button>
                <button classList={{ active: view() === 'time' }} onClick={() => setView('time')}>
                  Время
                </button>
                <button classList={{ active: view() === 'places' }} onClick={() => setView('places')}>
                  Места
                </button>
                <button classList={{ active: view() === 'records' }} onClick={() => setView('records')}>
                  Документы
                </button>
                <button classList={{ active: drawer() === 'groups' }} onClick={() => toggleDrawer('groups')}>
                  Группы
                </button>
                <button classList={{ active: drawer() === 'search' }} onClick={() => toggleDrawer('search')}>
                  Поиск
                </button>
                <button id="theme-toggle" onClick={toggleTheme} title="Переключить тему (Бумага / Графит)">
                  {dark() ? 'Бумага' : 'Графит'}
                </button>
              </nav>
            </header>

            <StageCanvas
              data={d()}
              graph={g()}
              palette={pal()}
              dark={dark()}
              view={view()}
              group={group()}
              treeScope={treeScope()}
              branchFilter={branchFilter()}
              selectedId={selectedPerson()}
              onOpenPerson={openPerson}
              onToggleBranch={toggleBranch}
              onSetGroup={handleSetGroup}
              onSetTreeScope={handleSetTreeScope}
              onControlsReady={(h) => {
                stageControls = h;
              }}
            />

            <RecordsView
              data={d()}
              visible={view() === 'records'}
              onOpenLightbox={(src, cap) => setLightbox({ src, cap })}
            />

            <PersonDrawer
              data={d()}
              graph={g()}
              palette={pal()}
              dark={dark()}
              personId={selectedPerson()}
              onClose={() => setSelectedPerson(null)}
              onOpenPerson={openPerson}
              onShowOnTree={(id) => {
                setView('tree');
                setSelectedPerson(id);
              }}
              onShowTimeline={() => setView('time')}
              onFlyToPerson={(id) => {
                setView('places');
                stageControls?.flyToPerson(id);
              }}
              onOpenLightbox={(src, cap) => setLightbox({ src, cap })}
            />

            <GroupsDrawer
              data={d()}
              open={drawer() === 'groups'}
              activeGroup={group()}
              onSelectGroup={handleSetGroup}
              onClose={() => setDrawer(null)}
            />

            <SearchDrawer
              data={d()}
              palette={pal()}
              dark={dark()}
              open={drawer() === 'search'}
              onSelectPerson={openPerson}
              onClose={() => setDrawer(null)}
            />

            <footer>
              <div class="legend" id="legend">
                <For each={pal().branchKeys}>
                  {(k) => {
                    const b = () => d().branches[k];
                    return (
                      <Show when={b()}>
                        <span
                          class="leg-item"
                          classList={{ dim: branchFilter() !== null && branchFilter() !== k }}
                          onClick={() => toggleBranch(k)}
                          title={b()!.sub}
                        >
                          <span class="dot" style={{ background: branchColor(pal(), k, dark()) }} />
                          {b()!.name.split(' · ')[0]}
                        </span>
                      </Show>
                    );
                  }}
                </For>

                <span
                  style={{
                    display: 'inline-flex',
                    'align-items': 'center',
                    gap: '8px',
                    'margin-left': '4px',
                    'padding-left': '8px',
                    'border-left': '1px solid var(--line)',
                    'font-size': '11px',
                    color: 'var(--muted)',
                  }}
                >
                  <span style={{ display: 'inline-flex', 'align-items': 'center', gap: '4px' }}>
                    <span
                      style={{
                        width: '14px',
                        height: '5.5px',
                        'border-radius': '3px',
                        background: sampleCol(),
                        display: 'inline-block',
                      }}
                    />
                    Прямые
                  </span>

                  <Show
                    when={view() === 'tree'}
                    fallback={
                      <span style={{ display: 'inline-flex', 'align-items': 'center', gap: '4px' }}>
                        <span
                          style={{
                            width: '7px',
                            height: '7px',
                            'border-radius': '50%',
                            background: sampleSoft(),
                            border: `1.2px solid ${sampleCol()}`,
                            display: 'inline-block',
                          }}
                        />
                        Братья/сёстры
                      </span>
                    }
                  >
                    <span style={{ display: 'inline-flex', 'align-items': 'center', gap: '4px' }}>
                      <span
                        style={{
                          width: '15px',
                          height: '9px',
                          'border-radius': '5px',
                          background: sampleSoft(),
                          border: `1.1px solid ${sampleCol()}`,
                          display: 'inline-flex',
                          'align-items': 'center',
                          'justify-content': 'center',
                        }}
                      >
                        <span
                          style={{
                            width: '9px',
                            height: '4px',
                            'border-radius': '2px',
                            background: sampleCol(),
                            display: 'block',
                          }}
                        />
                      </span>
                      Боковая родня (крупнее — больше)
                    </span>
                  </Show>

                  <span style={{ display: 'inline-flex', 'align-items': 'center', gap: '4px' }}>
                    <span
                      style={{
                        width: '13px',
                        height: '5px',
                        'border-radius': '2.5px',
                        background: 'var(--bg)',
                        border: `1.3px dashed ${sampleCol()}`,
                        display: 'inline-block',
                      }}
                    />
                    Гипотезы
                  </span>

                  <Show when={showNonBloodLegend()}>
                    <span style={{ display: 'inline-flex', 'align-items': 'center', gap: '4px' }}>
                      <span
                        style={{
                          width: '6.5px',
                          height: '6.5px',
                          'border-radius': '1px',
                          background: neutralFill(dark()),
                          border: `1px solid ${neutralStroke(dark())}`,
                          transform: 'rotate(45deg)',
                          display: 'inline-block',
                        }}
                      />
                      Свойств./крёст.
                    </span>
                  </Show>
                </span>
              </div>
              <div class="hint" id="footer-hint">
                {footerHint()}
              </div>
            </footer>

            <Lightbox
              src={lightbox()?.src ?? null}
              caption={lightbox()?.cap ?? ''}
              onClose={() => setLightbox(null)}
            />
          </>
        );
      }}
    </Show>
  );
}
