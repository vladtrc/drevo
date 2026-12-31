import { For, Show, createEffect, createMemo, createSignal } from 'solid-js';
import type { SiteData } from '../types';
import { branchColor, isNonBlood, neutralStroke, type ThemePalette } from '../colors';

interface SearchDrawerProps {
  data: SiteData;
  palette: ThemePalette;
  dark: boolean;
  open: boolean;
  onSelectPerson: (id: string) => void;
  onClose: () => void;
}

export function SearchDrawer(props: SearchDrawerProps) {
  const [query, setQuery] = createSignal('');
  let inputRef: HTMLInputElement | undefined;

  createEffect(() => {
    if (props.open && inputRef) {
      setTimeout(() => inputRef?.focus(), 60);
    }
  });

  const hits = createMemo(() => {
    const s = query().trim().toLowerCase().replace(/ё/g, 'е');
    return props.data.persons
      .filter((p) => {
        if (!s) return true;
        const hay = `${p.id} ${p.full_label} ${p.orig_name} ${p.relLabel} ${p.places_full} ${p.notes}`
          .toLowerCase()
          .replace(/ё/g, 'е');
        return hay.includes(s);
      })
      .slice(0, 45);
  });

  return (
    <aside id="drawer-search" class="drawer" classList={{ open: props.open }}>
      <div class="drawer-head">
        <div>
          <h3>Поиск по архиву</h3>
          <div class="sub">Фамилия, место, год или шифр</div>
        </div>
        <button class="close-btn" onClick={props.onClose} title="Закрыть">
          ×
        </button>
      </div>
      <div class="drawer-body">
        <input
          ref={inputRef}
          id="search-input"
          type="search"
          placeholder={props.data.meta.searchPlaceholder}
          value={query()}
          onInput={(e) => setQuery(e.currentTarget.value)}
        />
        <div id="search-hits">
          <Show
            when={hits().length > 0}
            fallback={<div style={{ color: 'var(--muted)', 'font-size': '13px', padding: '10px 0' }}>Ничего не найдено</div>}
          >
            <For each={hits()}>
              {(p) => (
                <div class="s-hit" onClick={() => props.onSelectPerson(p.id)}>
                  <span
                    class="dot"
                    style={{
                      background: isNonBlood(p)
                        ? neutralStroke(props.dark)
                        : branchColor(props.palette, p.branch, props.dark),
                    }}
                  />
                  <div>
                    <div style={{ 'font-size': '13px', 'font-weight': 500, color: 'var(--ink)' }}>{p.name}</div>
                    <div style={{ 'font-size': '11px', color: 'var(--muted)' }}>
                      {[p.relLabel || p.lifespan, p.place].filter(Boolean).join(' · ')}
                    </div>
                  </div>
                </div>
              )}
            </For>
          </Show>
        </div>
      </div>
    </aside>
  );
}
