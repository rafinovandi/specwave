import type { ComponentChildren } from 'preact';

type Props = {
  /** Stable id; the heading gets `${id}-title`. */
  id: string;
  /** Two-digit position shown beside the title; decorative. */
  index: string;
  title: string;
  /** Landmark element. nav for the change switcher, aside for the detail panel. */
  as?: 'section' | 'nav' | 'aside';
  className?: string;
  /** Text beside the heading, such as the crew counts. Not part of the landmark's name. */
  meta?: ComponentChildren;
  children: ComponentChildren;
};

/** A labelled dashboard region (FR-80): a landmark named by its heading. */
export function Region({ id, index, title, as = 'section', className, meta, children }: Props) {
  const Tag = as;
  const titleId = `${id}-title`;
  return (
    <Tag class={className ? `sw-region ${className}` : 'sw-region'} aria-labelledby={titleId} data-region={id}>
      <div class="sw-region__head">
        <span class="sw-region__index" aria-hidden="true">
          {index}
        </span>
        <h2 id={titleId} class="sw-region__title">
          {title}
        </h2>
        {meta}
      </div>
      <div class="sw-region__body">{children}</div>
    </Tag>
  );
}
