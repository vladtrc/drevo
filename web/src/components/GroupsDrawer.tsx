import { For, Show } from 'solid-js';
import type { SiteData } from '../types';

interface GroupsDrawerProps {
  data: SiteData;
  open: boolean;
  activeGroup: string;
  onSelectGroup: (id: string) => void;
  onClose: () => void;
}

export function GroupsDrawer(props: GroupsDrawerProps) {
  const countFor = (gid: string) =>
    gid === 'all'
      ? props.data.persons.length
      : props.data.persons.filter((p) => p.groups.includes(gid)).length;

  return (
    <aside id="drawer-groups" class="drawer" classList={{ open: props.open }}>
      <div class="drawer-head">
        <div>
          <h3>Группы и фильтры</h3>
          <div class="sub">Подсвечивает нужную эпоху, род или гнездо</div>
        </div>
        <button class="close-btn" onClick={props.onClose} title="Закрыть">
          ×
        </button>
      </div>
      <div class="drawer-body" id="groups-body">
        <For each={props.data.groups}>
          {(g, idx) => {
            const prevSec = () => (idx() > 0 ? props.data.groups[idx() - 1].section : null);
            return (
              <>
                <Show when={g.section && g.section !== prevSec()}>
                  <div class="grp-sec">{g.section}</div>
                </Show>
                <div
                  class="grp-row"
                  classList={{ active: props.activeGroup === g.id }}
                  onClick={() => props.onSelectGroup(g.id)}
                >
                  <div>
                    <div class="gt">{g.title}</div>
                    <div class="gs">{g.sub}</div>
                  </div>
                  <div class="gc">{countFor(g.id)}</div>
                </div>
              </>
            );
          }}
        </For>
      </div>
    </aside>
  );
}
