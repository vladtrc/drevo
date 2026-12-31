import { For, Show, createMemo, createSignal } from 'solid-js';
import type { SiteData } from '../types';

interface RecordsViewProps {
  data: SiteData;
  visible: boolean;
  onOpenLightbox: (src: string, caption: string) => void;
}

type RecordCategory = 'all' | 'archive' | 'family' | 'portrait';

export function RecordsView(props: RecordsViewProps) {
  const [cat, setCat] = createSignal<RecordCategory>('all');

  const filtered = createMemo(() => {
    const c = cat();
    return props.data.records.filter((r) => c === 'all' || r.cat === c);
  });

  const tabs: { id: RecordCategory; label: () => string }[] = [
    { id: 'all', label: () => `Все (${props.data.records.length})` },
    { id: 'archive', label: () => 'Архивные сканы' },
    { id: 'family', label: () => 'Семейные документы' },
    { id: 'portrait', label: () => 'Портреты' },
  ];

  return (
    <div id="records-view" classList={{ show: props.visible }}>
      <div class="rec-header">
        <div>
          <h2>Архивные сканы, семейные документы и письма</h2>
          <p>{props.data.records.length} верифицированных изображений из архивных и семейных источников</p>
        </div>
        <div class="pills" id="rec-pills">
          <For each={tabs}>
            {(t) => (
              <button class="pill" classList={{ active: cat() === t.id }} onClick={() => setCat(t.id)}>
                {t.label()}
              </button>
            )}
          </For>
        </div>
      </div>

      <div class="rec-grid" id="rec-grid">
        <Show
          when={filtered().length > 0}
          fallback={<div style={{ color: 'var(--muted)', 'font-size': '13px', padding: '16px 0' }}>Нет изображений в этой категории</div>}
        >
          <For each={filtered()}>
            {(r) => (
              <div class="rec-card" onClick={() => props.onOpenLightbox(r.img, `[${r.id}] ${r.title}`)}>
                <img src={r.thumb || r.img} loading="lazy" alt={r.title} />
                <div class="rec-body">
                  <div class="rec-meta">
                    <span>{r.id}</span>
                    <span>{r.date}</span>
                  </div>
                  <h3>{r.title}</h3>
                  <p>{r.ref || r.summary}</p>
                </div>
              </div>
            )}
          </For>
        </Show>
      </div>

      <div class="letters-box">
        <h3 id="files-heading">
          {props.data.letters.length > 0
            ? `Готовые письма в архивы (${props.data.letters.length}) и файлы дела`
            : 'Экспорт'}
        </h3>
        <div class="letters-grid" id="letters-grid">
          <For each={props.data.letters}>
            {(l) => (
              <div class="letter-card">
                <div>
                  <h4>{l.title}</h4>
                  <p>{l.desc}</p>
                </div>
                <a href={l.href} target="_blank" rel="noopener">
                  Открыть письмо →
                </a>
              </div>
            )}
          </For>
          <div class="letter-card" style={{ background: 'var(--soft)' }}>
            <div>
              <h4>Архив и экспорт</h4>
              <p>Все подтверждённые персоны в формате GEDCOM 5.5.1.</p>
            </div>
            <div>
              <a href={props.data.gedcomUrl} target="_blank" rel="noopener">
                family.ged
              </a>
            </div>
          </div>
        </div>
      </div>
    </div>
  );
}
