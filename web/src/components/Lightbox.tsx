import { Show } from 'solid-js';

interface LightboxProps {
  src: string | null;
  caption: string;
  onClose: () => void;
}

export function Lightbox(props: LightboxProps) {
  return (
    <div id="lightbox" classList={{ show: props.src !== null }} onClick={props.onClose}>
      <Show when={props.src}>
        {(s) => (
          <>
            <img id="lb-img" src={s()} alt={props.caption} onClick={(e) => e.stopPropagation()} />
            <div class="cap" id="lb-cap">
              {props.caption}
            </div>
          </>
        )}
      </Show>
    </div>
  );
}
