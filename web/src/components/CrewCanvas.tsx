import { useCallback, useEffect, useLayoutEffect, useMemo, useRef, useState } from 'preact/hooks';
import { t, tn, useLang } from '../i18n';
import { liveStore } from '../state/live';
import { scopeToChange, useSelected } from '../state/selection';
import { get } from '../state/store';
import { handoffs, type HandoffQueue } from '../state/handoffQueue';
import { translation } from '../state/wireWalk';
import type { State } from '../state/types';
import { AgentCard, cardName } from './AgentCard';
import { lastMessageOf, newestPerReceiver } from './last-message';
import { RunCard } from './RunCard';
import { AgentDetail } from './AgentDetail';
import { CanvasZoomBar } from './CanvasZoomBar';
import { CommandPanel } from './CommandPanel';
import { buildCrew, cardStatus, displayStatus, RUN_KEY_PREFIX } from './crew-model';
import { EmptyState } from './EmptyState';
import { fmt } from './format';
import { HandoffSpark } from './HandoffSpark';
import { CrewIcon } from './icons';
import { Region } from './Region';
import { statusWord, type BadgeStatus } from './StatusBadge';
import { useCanvasZoom } from './useCanvasZoom';
import { useNarrow } from './useNarrow';
import { type Box, createRouter, polylinePath, ROUTE_MAX_CARDS } from './wire-route';
import { WorkflowCard } from './WorkflowCard';

/**
 * The plain wire from the parent card's bottom edge to the child card's top
 * edge, in stage coordinates: down from the parent, across in the gap just
 * above the child, then down into the child, with rounded corners. It ignores
 * the cards in between, so it is only the fallback for a crew too large to
 * route (see `ROUTE_MAX_CARDS`) or a layout with no clear route; the wires of
 * a normal crew come from `createRouter`, which keeps to the gaps between
 * cards. A child that is not below its parent gets a curve.
 */
export function wirePath(x1: number, y1: number, x2: number, y2: number): string {
  const r = (n: number): number => Math.round(n * 10) / 10;
  if (y2 - y1 < 24) {
    const dy = Math.max(20, Math.abs(y2 - y1) / 2);
    return `M${r(x1)} ${r(y1)}C${r(x1)} ${r(y1 + dy)} ${r(x2)} ${r(y2 - dy)} ${r(x2)} ${r(y2)}`;
  }
  if (Math.abs(x2 - x1) < 1) return `M${r(x1)} ${r(y1)}V${r(y2)}`;
  const ym = y2 - 16;
  const dir = x2 > x1 ? 1 : -1;
  const c = Math.min(8, Math.abs(x2 - x1) / 2, ym - y1);
  return `M${r(x1)} ${r(y1)}V${r(ym - c)}Q${r(x1)} ${r(ym)} ${r(x1 + dir * c)} ${r(ym)}H${r(x2 - dir * c)}Q${r(x2)} ${r(ym)} ${r(x2)} ${r(ym + c)}V${r(y2)}`;
}

type Paths = Record<string, string>;

const samePaths = (a: Paths, b: Paths): boolean => {
  const ka = Object.keys(a);
  return ka.length === Object.keys(b).length && ka.every((k) => a[k] === b[k]);
};

/**
 * Wire geometry from measured card boxes. Recomputed only when the layout
 * changes: a card or link added or removed (the signature), or a resize of the
 * stage or of any card, and batched into one animation frame. A change to
 * activity text alone moves no box, so it costs no measuring.
 */
function useWires(
  stage: { current: HTMLElement | null },
  cards: { current: Map<string, HTMLElement> },
  boxEls: { current: Map<string, HTMLElement> },
  edges: { from: string; to: string }[],
  signature: string,
): Paths {
  const [paths, setPaths] = useState<Paths>({});
  const edgesRef = useRef(edges);
  edgesRef.current = edges;
  const frame = useRef(0);

  const measure = useCallback(() => {
    frame.current = 0;
    const st = stage.current;
    if (st === null) return;
    const base = st.getBoundingClientRect();
    // The stage is scaled by the zoom (FR-39): screen pixels are stage pixels times s, so every
    // difference of screen boxes is divided by s to give stage coordinates. s is 1 with no layout.
    const w = st.offsetWidth;
    const s = w > 0 && base.width > 0 ? base.width / w : 1;
    // Resting boxes: a card's entry animation moves it by a transform (in the card's own pixels),
    // which a resize observer never reports, so the transform is taken back out here.
    const boxes = new Map<string, Box>();
    for (const [cardKey, cardEl] of cards.current) {
      // A run sub-card sits inside its head's stack: the stack is the head's box, so a wire to a spawned
      // child leaves below the last run and crosses none (ADR-077).
      if (cardKey.startsWith(RUN_KEY_PREFIX)) continue;
      const key = cardKey;
      const el = boxEls.current.get(key) ?? cardEl;
      const r = el.getBoundingClientRect();
      const [tx, ty] = translation(getComputedStyle(el).transform);
      boxes.set(key, { left: (r.left - base.left) / s - tx, top: (r.top - base.top) / s - ty, right: (r.right - base.left) / s - tx, bottom: (r.bottom - base.top) / s - ty });
    }
    const router = boxes.size <= ROUTE_MAX_CARDS ? createRouter(boxes) : null;
    const next: Paths = {};
    for (const e of edgesRef.current) {
      const a = boxes.get(e.from);
      const b = boxes.get(e.to);
      if (a === undefined || b === undefined) continue;
      const pts = router === null ? null : router.route(e.from, e.to);
      next[e.to] = pts !== null ? polylinePath(pts) : wirePath((a.left + a.right) / 2, a.bottom, (b.left + b.right) / 2, b.top);
    }
    setPaths((prev) => (samePaths(prev, next) ? prev : next));
  }, [stage, cards, boxEls]);

  const schedule = useCallback(() => {
    if (frame.current !== 0) return;
    frame.current = requestAnimationFrame(measure);
  }, [measure]);

  useLayoutEffect(() => {
    schedule();
  }, [signature, schedule]);

  useEffect(() => {
    if (typeof ResizeObserver === 'undefined') return;
    const ro = new ResizeObserver(schedule);
    if (stage.current !== null) ro.observe(stage.current);
    for (const el of cards.current.values()) ro.observe(el);
    for (const el of boxEls.current.values()) ro.observe(el);
    return () => ro.disconnect();
  }, [signature, schedule, stage, cards, boxEls]);

  useEffect(
    () => () => {
      if (frame.current !== 0) cancelAnimationFrame(frame.current);
      frame.current = 0;
    },
    [],
  );
  return paths;
}

/** At most this many status changes are announced at once, so a burst does not flood a screen reader. */
const MAX_ANNOUNCED = 3;

/**
 * The `aria-live` fallback for motion (NFR-09): each card whose status changed
 * or that appeared is announced as text, so a viewer who prefers reduced motion
 * (and a screen reader user) still learns of it.
 */
function useAnnouncement(model: ReturnType<typeof buildCrew>): string {
  const seen = useRef(new Map<string, string>());
  // Kept as the card and its status, not as text, so a change of language re-words what is still announced.
  const [said, setSaid] = useState<{ key: string; status: BadgeStatus }[]>([]);
  useEffect(() => {
    // One line per agent: a run sub-card names the run and takes the place of the head's line for the same agent.
    const byAgent = new Map<string, { key: string; status: BadgeStatus }>();
    for (const key of model.order) {
      const card = model.cards.get(key)!;
      const who = card.workflow !== null ? key : card.agent.id;
      if (!byAgent.has(who) || card.runOf !== null) byAgent.set(who, { key, status: cardStatus(card) });
    }
    const changed: { key: string; status: BadgeStatus }[] = [];
    const first = seen.current.size === 0;
    const now = new Map<string, string>();
    for (const [who, line] of byAgent) {
      now.set(who, line.status);
      if (!first && seen.current.get(who) !== line.status) changed.push(line);
    }
    seen.current = now;
    if (changed.length > 0) setSaid(changed.slice(-MAX_ANNOUNCED));
  }, [model]);
  return said
    .flatMap(({ key, status }) => {
      const card = model.cards.get(key);
      if (card === undefined) return [];
      const vars = { name: cardName(card), n: card.runIndex, status: statusWord(status) };
      return [fmt(card.runOf !== null ? 'crew.announce.run' : 'crew.announce', vars)];
    })
    .join('. ');
}

const COUNT_SEPARATOR = ' \u00B7 ';

/**
 * "N running · N blocked · N agents" beside the crew heading (FR-30). Plain text, no live region
 * (a fan-out would announce on every frame; status changes are announced by the canvas's status
 * region) and no tab stop.
 */
function CrewCounts({ running, blocked, total }: { running: number; blocked: number; total: number }) {
  return (
    <p class="sw-crew__counts" data-testid="crew-counts">
      <span data-testid="count-running">{fmt('crew.count.running', { n: running })}</span>
      {COUNT_SEPARATOR}
      <span data-testid="count-blocked">{fmt('crew.count.blocked', { n: blocked })}</span>
      {COUNT_SEPARATOR}
      <span data-testid="count-agents">{tn('crew.count.agents', total)}</span>
    </p>
  );
}

/** What a click can mean besides "I clicked nothing": a native control, a widget role, or an element that marks itself with `data-sw-action` (a message row). */
const ACTION =
  'a[href], button, input, select, textarea, summary, label, [role="button"], [role="link"], [role="tab"], [role="option"], [role="menuitem"], [role="checkbox"], [role="radio"], [role="switch"], [data-sw-action]';

/**
 * An action is an element that does something when clicked: it matches `ACTION`, and the drawer stays open for it. An
 * element that only takes focus (`tabindex` alone: a heading, a status indicator, an approval card's body, a listbox) is
 * a focus target, not an action, so a click on it is an empty area.
 */
const isAction = (el: Element): boolean => el.matches(ACTION);

type ViewProps = {
  state: State;
  /** The selected change; "" is Unassigned. The canvas shows its agents, the agents with no change, and the orchestrator. null or omitted shows every change. */
  changeId?: string | null;
  /** Where hand-offs play from and the command panel's light goes; default the dashboard's queue. */
  queue?: HandoffQueue;
};

/**
 * The crew canvas with the agent detail drawer over its right edge (FR-80,
 * FR-30 to FR-35, ADR-080): the orchestrator at the root, sub-agent cards beneath their parents
 * in rows by depth, grouped by change with "Unassigned" last, and one SVG of
 * wires drawn from the measured card positions. It reads the projection and
 * writes nothing. The cards form a `tree` (arrow keys, Home, End, Enter).
 */
export function CrewCanvasView({ state, changeId = null, queue = handoffs }: ViewProps) {
  // The counts, run labels, and card facts are worded here: re-render when the language changes.
  useLang();
  const crewTitle = t('crew.title');
  // Workflow run cards whose members are hidden (FR-36: Enter toggles them). View state only.
  const [collapsed, setCollapsed] = useState<ReadonlySet<string>>(() => new Set());
  const scoped = useMemo(() => (changeId === null ? state : scopeToChange(state, changeId)), [state.agents, state.groups, state.changes, state.workflows, changeId]);
  const model = useMemo(() => buildCrew(scoped, collapsed), [scoped, collapsed]);
  const [selected, setSelected] = useState<string | null>(null);
  const [focusKey, setFocusKey] = useState<string | null>(null);
  const stage = useRef<HTMLDivElement | null>(null);
  const cardEls = useRef(new Map<string, HTMLElement>());
  // The element measured as a card's box for wires: a head's stack of runs, else the card itself (ADR-077).
  const boxEls = useRef(new Map<string, HTMLElement>());
  const panel = useRef<HTMLDialogElement | null>(null);
  const focusPanel = useRef(false);
  // Set while the drawer opens or closes: focus moving to the dialog and back to the card is no reason to scroll the canvas.
  const quiet = useRef(false);
  const narrow = useNarrow();
  const edges = model.edges;
  const empty = model.order.length === 0;
  const paths = useWires(stage, cardEls, boxEls, edges, model.signature);
  const zoom = useCanvasZoom(!empty, stage, cardEls, model.signature);
  const announcement = useAnnouncement(model);
  const lastTo = useMemo(() => newestPerReceiver(state.messages), [state.messages]);
  // Crew counts (FR-30): agents on the canvas, each counted once, a paused agent as paused rather than running.
  const counts = useMemo(() => {
    const ids = Object.keys(scoped.agents);
    let running = 0;
    let blocked = 0;
    for (const id of ids) {
      const a = scoped.agents[id]!;
      if (displayStatus(a) === 'running') running++;
      else if (a.status === 'blocked') blocked++;
    }
    return { running, blocked, total: ids.length };
  }, [scoped.agents]);

  const setEl = useCallback((key: string, el: HTMLElement | null) => {
    if (el === null) cardEls.current.delete(key);
    else cardEls.current.set(key, el);
  }, []);
  const setBox = useCallback((key: string, el: HTMLElement | null) => {
    if (el === null) boxEls.current.delete(key);
    else boxEls.current.set(key, el);
  }, []);

  // A selection or roving focus on a card that has gone is dropped. Focus that fell to the page body (the chosen card or the sheet that held it was removed) goes to the canvas's tab stop; focus that is elsewhere stays put.
  const selectedCard = selected === null ? undefined : model.cards.get(selected);
  const tabKey = focusKey !== null && model.cards.has(focusKey) ? focusKey : (model.order[0] ?? null);
  useEffect(() => {
    if (selected === null || selectedCard !== undefined) return;
    setSelected(null);
    const active = document.activeElement;
    if ((active === null || active === document.body) && tabKey !== null) cardEls.current.get(tabKey)?.focus({ preventScroll: true });
  }, [selected, selectedCard, tabKey]);

  useEffect(() => {
    quiet.current = false;
    if (selected !== null && focusPanel.current) {
      focusPanel.current = false;
      panel.current?.focus({ preventScroll: true });
    }
  }, [selected]);

  /** How much of the viewport's inline end the open drawer covers; 0 when it is closed, a modal sheet, or not laid out. */
  const drawerInset = useCallback((): number => {
    const d = panel.current;
    const vp = zoom.viewport.current;
    if (d === null || vp === null || !d.open || d.dataset.mode !== 'drawer') return 0;
    const dr = d.getBoundingClientRect();
    if (dr.width <= 0) return 0;
    return Math.max(0, vp.getBoundingClientRect().right - dr.left);
  }, [zoom]);

  // Roving focus follows the card that took focus; one that took it from the keyboard is scrolled into the part the drawer leaves free.
  const focusCard = useCallback(
    (key: string) => {
      setFocusKey(key);
      const el = cardEls.current.get(key);
      if (el !== undefined && !quiet.current) zoom.revealCard(el, drawerInset());
    },
    [zoom, drawerInset],
  );

  const open = useCallback((key: string, viaKeyboard: boolean) => {
    focusPanel.current = viaKeyboard;
    if (panel.current === null) quiet.current = true;
    setSelected(key);
    setFocusKey(key);
    if (viaKeyboard && panel.current !== null) {
      focusPanel.current = false;
      panel.current.focus({ preventScroll: true });
    }
  }, []);

  const toggle = useCallback((key: string) => {
    setFocusKey(key);
    setCollapsed((prev) => {
      const next = new Set(prev);
      if (next.has(key)) next.delete(key);
      else next.add(key);
      return next;
    });
  }, []);

  // Closing hands focus back to the card that opened the drawer; the canvas, not the browser, scrolls it into view (FR-39).
  // Escape pressed on a card leaves focus on that card (`returnFocus` false). A click that closes the drawer leaves the canvas
  // where the user clicked (`reveal` false), so the card under the pointer does not move away.
  const close = useCallback(
    ({ returnFocus = true, reveal = true }: { returnFocus?: boolean; reveal?: boolean } = {}) => {
      const key = selected;
      setSelected(null);
      if (key === null || !returnFocus) return;
      const el = cardEls.current.get(key);
      if (el === undefined) return;
      // A modal sheet makes the page inert while it is open, so the card cannot take focus until the sheet is closed (it unmounts after this render).
      const d = panel.current;
      if (d !== null && d.open && d.dataset.mode === 'sheet') d.close();
      // The drawer is still mounted here, so the focus event must not reveal the card clear of it; the reveal is for the drawer gone.
      quiet.current = true;
      el.focus({ preventScroll: true });
      quiet.current = false;
      if (reveal) zoom.revealCard(el, 0);
    },
    [selected, zoom],
  );

  // A pointer click on an empty area outside the wide drawer closes it and does nothing else (FR-35, ADR-080): an action
  // (a native control, a widget role, or a `data-sw-action` element such as a message-stream row; `tabindex` alone makes
  // a focus target, not an action) only runs its own job and never closes it, a card decides for itself, and so do a pan (its click never
  // reaches the document: `useCanvasZoom` swallows it in the capture phase), a text selection, a keyboard click
  // (`detail` 0), and an unsent note. Focus moves only when it would be lost. A passive effect, so the click that opened
  // the drawer is over before the listener exists.
  const wide = selectedCard !== undefined && !narrow;
  useEffect(() => {
    if (!wide) return;
    const onDocClick = (e: MouseEvent): void => {
      if (e.detail === 0) return;
      const d = panel.current;
      if (d === null) return;
      // The path is fixed when the click is dispatched; a target that removed itself on the way (Resend, Cancel) is no longer in the tree.
      const path = e.composedPath();
      if (path.includes(d)) return;
      if (path.some((n) => n instanceof Element && (n.matches('[role="treeitem"]') || isAction(n)))) return;
      const sel = window.getSelection();
      if (sel !== null && !sel.isCollapsed) return;
      for (const box of d.querySelectorAll('textarea')) if (box.value !== '') return;
      // Focus the click placed outside the drawer stays; focus inside the drawer, or lost to the body, goes back to the card.
      const active = document.activeElement;
      const placed = active !== null && active !== document.body && !d.contains(active);
      close({ returnFocus: !placed, reveal: false });
    };
    document.addEventListener('click', onDocClick);
    return () => document.removeEventListener('click', onDocClick);
  }, [wide, close]);

  // A pointer click on a card opens its drawer or moves it there; on the open card it keeps the drawer open, whatever the
  // click's `detail` (no toggle: a double click never closes and remounts it, and an unsent note is never lost; D9).
  // Enter and Space are the tree's key handler.
  const choose = useCallback((key: string) => open(key, false), [open]);

  const move = (key: string | undefined): void => {
    if (key === undefined) return;
    setFocusKey(key);
    // The canvas, not the browser, scrolls the card into view (FR-39): the zoom stays as it is.
    cardEls.current.get(key)?.focus({ preventScroll: true });
  };

  const onKeyDown = (e: KeyboardEvent): void => {
    const el = (e.target as HTMLElement).closest<HTMLElement>('[role="treeitem"]');
    const key = el?.dataset.key;
    if (key === undefined) return;
    const card = model.cards.get(key);
    if (card === undefined) return;
    const i = model.order.indexOf(key);
    switch (e.key) {
      case 'ArrowDown':
        move(model.order[i + 1]);
        break;
      case 'ArrowUp':
        move(model.order[i - 1]);
        break;
      case 'ArrowRight':
        move(card.children[0]);
        break;
      case 'ArrowLeft':
        move(card.parent ?? undefined);
        break;
      case 'Home':
        move(model.order[0]);
        break;
      case 'End':
        move(model.order[model.order.length - 1]);
        break;
      case 'Enter':
      case ' ':
        // A workflow run card shows or hides its members and keeps focus; an agent card opens its detail.
        if (card.workflow !== null) toggle(key);
        else open(key, true);
        break;
      case 'Escape':
        if (selected === null) return;
        close({ returnFocus: false });
        break;
      default:
        return;
    }
    e.preventDefault();
  };

  const parentName = (key: string): string => {
    const p = model.cards.get(key)?.parent;
    const pc = p === null || p === undefined ? undefined : model.cards.get(p);
    return pc === undefined ? '' : cardName(pc);
  };
  const renderCard = (key: string) => {
    const card = model.cards.get(key)!;
    if (card.workflow !== null) {
      return (
        <WorkflowCard
          key={key}
          card={card}
          parentName={parentName(key)}
          expanded={!collapsed.has(key)}
          tabbable={tabKey === key}
          onToggle={toggle}
          onFocusCard={focusCard}
          setEl={setEl}
        />
      );
    }
    if (card.runOf !== null) {
      return (
        <RunCard
          key={key}
          card={card}
          parentName={cardName(model.cards.get(card.runOf)!)}
          selected={selected === key}
          tabbable={tabKey === key}
          onOpen={choose}
          onFocusCard={focusCard}
          setEl={setEl}
        />
      );
    }
    const head = (
      <AgentCard
        key={key}
        card={card}
        parentName={parentName(key)}
        selected={selected === key}
        tabbable={tabKey === key}
        onOpen={choose}
        onFocusCard={focusCard}
        setEl={setEl}
        session={state.session.id}
        change={card.isRoot ? undefined : get(scoped.changes, card.agent.change_id)}
        last={lastMessageOf(state, lastTo, card.agent.id)}
      />
    );
    if (card.runKeys.length === 0) return head;
    // A head with runs: the head card and one sub-card per run in one stack, measured as one box for wires.
    return (
      <div class="sw-agent-stack" key={key} ref={(el: HTMLElement | null) => setBox(key, el)} data-testid="agent-stack" data-stack={key}>
        {head}
        {card.runKeys.map(renderCard)}
        {card.earlierRuns > 0 && (
          <p class="sw-agent-stack__earlier" data-testid="earlier-runs">
            {tn('card.earlierRuns', card.earlierRuns)}
          </p>
        )}
      </div>
    );
  };

  // A run's panel names the card that spawned the run, not its head.
  const detailParentKey = selectedCard === undefined ? null : selectedCard.runOf !== null ? (model.cards.get(selectedCard.runOf)?.parent ?? null) : selectedCard.parent;
  const detailParent = detailParentKey === null ? null : (model.cards.get(detailParentKey) ?? null);

  const rootCard = model.root === null ? null : model.cards.get(model.root)!;

  // The drawer overlays the canvas, so while it is open and wide the scroll range grows by its width (no reflow, ADR-080).
  const spacer = selectedCard !== undefined && !narrow;

  return (
    <>
      <Region id="crew" index="05" title={crewTitle} className="sw-region--crew" meta={empty ? undefined : <CrewCounts {...counts} />}>
        <CommandPanel state={state} queue={queue} />
        {empty ? (
          <div class="sw-canvas">
            <EmptyState id="crew" icon={<CrewIcon />} title={t('crew.empty')} hint={t('crew.hint')} region={crewTitle} />
            <HandoffSpark queue={queue} />
          </div>
        ) : (
          <div
            class="sw-canvas sw-canvas--live"
            onKeyDown={(e) => {
              // The drawer is a child of the canvas; its own keys (a button, the note box) are not zoom keys.
              if ((e.target as Element).closest('dialog') !== null) return;
              zoom.onKey(e);
            }}
          >
            <CanvasZoomBar controls={zoom.controls} announced={zoom.announced} />
            <div class="sw-crew__frame">
              <div class="sw-crew__scroll" ref={zoom.viewport} data-testid="crew-viewport">
                <div class="sw-crew__sizer" ref={zoom.sizer}>
                  {spacer && <span class="sw-crew__spacer" aria-hidden="true" data-testid="crew-spacer" />}
                  <div class="sw-crew__stage" ref={stage} data-testid="crew-canvas">
                    <svg class="sw-wires" aria-hidden="true" focusable="false" data-testid="crew-wires">
                      {edges.map((e) => (
                        <path
                          key={e.to}
                          class={`sw-wire sw-wire--${e.link}`}
                          data-testid="wire"
                          data-from={e.from}
                          data-to={e.to}
                          data-link={e.link}
                          stroke-dasharray={e.link === 'explicit' ? undefined : '6 5'}
                          d={paths[e.to] ?? ''}
                        />
                      ))}
                    </svg>
                    <HandoffSpark queue={queue} />
                    <div class="sw-crew__tree" role="tree" aria-label={t('crew.tree')} onKeyDown={onKeyDown}>
                      {rootCard !== null && (
                        <div class="sw-crew__root" role="group" aria-label={t('crew.orchestrator')}>
                          {renderCard(rootCard.key)}
                        </div>
                      )}
                      <div class="sw-crew__sections">
                        {model.sections.map((s) => {
                          const name = s.change === '' ? t('crew.unassigned') : s.name;
                          const headId = `crew-section-${s.change === '' ? 'unassigned' : s.change}`;
                          return (
                            <div
                              class={s.change === '' ? 'sw-crew__section sw-crew__section--unassigned' : 'sw-crew__section'}
                              role="group"
                              aria-labelledby={headId}
                              data-testid="crew-section"
                              data-change={s.change}
                              key={s.change}
                            >
                              <div class="sw-crew__section-name" id={headId}>
                                {s.change === '' ? name : fmt('crew.section', { name })}
                              </div>
                              {s.rows.map((r) => (
                                <div class="sw-crew__row" key={r.depth} data-depth={r.depth}>
                                  {r.keys.map(renderCard)}
                                </div>
                              ))}
                            </div>
                          );
                        })}
                      </div>
                    </div>
                  </div>
                </div>
              </div>
              {selectedCard !== undefined && (
                <AgentDetail
                  card={selectedCard}
                  state={state}
                  parent={detailParent}
                  onClose={() => close()}
                  panelRef={panel}
                  modal={narrow}
                />
              )}
            </div>
          </div>
        )}
        <div class="sw-vh" role="status" aria-atomic="true" data-testid="crew-announce">
          {announcement}
        </div>
      </Region>
    </>
  );
}

/** The canvas wired to the dashboard's live store (main.tsx starts the driver). */
export function CrewCanvas() {
  const { state, id } = useSelected(liveStore);
  return <CrewCanvasView state={state} changeId={id} />;
}
