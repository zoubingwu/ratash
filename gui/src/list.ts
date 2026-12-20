import {
  batch,
  computed,
  effect,
  signal,
  untracked,
  type InputRef,
  type ListRef,
  type ReadonlyListSource,
} from "nsh";
import { errorText, type Model } from "./model";

export function searchField(model: Model) {
  let input: InputRef | undefined;
  const query = signal("");
  const starting = model.find();
  effect(() => {
    if (model.find() !== starting) input?.focus();
  });
  return {
    query,
    input: (ref: InputRef) => {
      input = ref;
    },
  };
}

// The native List owns geometry. Cache the visible pages and one on either side.
export function windowed<Row, Page extends { rows: Row[]; total: number }>(
  key: () => string,
  reload: () => string,
  fetch: (offset: number, refresh: boolean) => Promise<Page>,
) {
  const head = signal<Page | null>(null);
  const cache = signal(new Map<number, Row[]>());
  const loading = signal(false);
  const refreshing = signal(false);
  const error = signal("");
  const updated = signal(0);
  const length = computed(() => head()?.total ?? 0);
  const source = computed<ReadonlyListSource<number>>(() => ({ length: length(), at: (n: number) => n }));
  let list: ListRef | undefined;
  let sequence = 0;
  let priorKey = "";
  let priorReload = "";
  let first = 0;
  let last = 0;
  let visibleCount = 1;
  let size = 1;
  let inFlight = new Set<number>();

  function nearby(offset: number) {
    return offset >= first - size && offset <= last + size;
  }

  function load(index: number) {
    const start = Math.floor(index / size) * size;
    if (start < 0 || start >= length() || cache().has(start) || inFlight.has(start) || inFlight.size >= 3)
      return;
    const token = sequence;
    inFlight.add(start);
    void fetch(start, false)
      .then((page) => {
        if (sequence !== token || !nearby(start)) return;
        cache.update((current) => {
          const next = new Map(current);
          for (const offset of current.keys()) if (!nearby(offset)) next.delete(offset);
          next.set(start, page.rows);
          return next;
        });
      })
      .catch((e) => {
        if (sequence === token) error.set(errorText(e));
      })
      .finally(() => {
        if (sequence !== token) return;
        inFlight.delete(start);
        if (!error()) fill();
      });
  }
  function fill() {
    for (let start = first; start <= last && inFlight.size < 3; start += size) load(start);
    load(last + size);
    if (first) load(first - size);
  }
  function move(start: number, end: number) {
    first = Math.floor(start / size) * size;
    last = Math.floor(end / size) * size;
    fill();
  }
  effect(() => {
    updated();
    const request = key();
    const revision = reload();
    const reset = priorKey !== request;
    const refresh = !priorReload || priorReload !== revision;
    const token = ++sequence;
    inFlight = new Set();
    loading.set(reset);
    refreshing.set(true);
    const timer = setTimeout(
      async () => {
        try {
          // New search terms can read the existing catalog during a refresh.
          // Re-run the current filter once the newer snapshot is available.
          priorReload = revision;
          const result = await fetch(0, refresh);
          if (token !== sequence) {
            if (refresh && priorReload === revision) updated.update((n) => n + 1);
            return;
          }
          const nextSize = Math.max(1, result.rows.length);
          const resetScroll = reset || first >= result.total;
          const start = resetScroll ? 0 : first;
          // Sorting does not change the viewable indices. Populate the entire
          // viewport before swapping rows even if no new layout event arrives.
          const end = Math.min(result.total, resetScroll ? visibleCount : last + 1);
          const pages = new Map<number, Row[]>();
          for (let index = start; index < end; index += nextSize) {
            const page = index === 0 ? result : await fetch(index, false);
            if (token !== sequence) return;
            pages.set(index, page.rows);
          }
          priorKey = request;
          size = nextSize;
          if (resetScroll) {
            first = 0;
            last = Math.floor(Math.max(0, end - 1) / size) * size;
            list?.scrollTo({ y: 0, animated: false });
          }
          batch(() => {
            cache.set(pages);
            head.set(result);
            error.set("");
            loading.set(false);
            refreshing.set(false);
          });
          fill();
        } catch (e) {
          if (refresh && priorReload === revision) priorReload = "";
          if (token === sequence) {
            error.set(errorText(e));
            loading.set(false);
            refreshing.set(false);
          }
        }
      },
      reset && priorKey ? 16 : 0,
    );
    return () => {
      clearTimeout(timer);
      sequence++;
    };
  });
  return {
    head,
    length,
    loading,
    refreshing,
    error,
    source,
    bind: (ref: ListRef) => {
      list = ref;
    },
    row: (index: number) => cache().get(Math.floor(index / size) * size)?.[index % size],
    view: (event: { viewableItems: { index: number }[] }) => {
      const items = event.viewableItems;
      if (items.length) {
        visibleCount = items.length;
        untracked(() => move(items[0].index, items[items.length - 1].index));
      }
    },
    scroll: (index: number) => {
      if (index < first || index >= last + size) move(index, index);
      list?.scrollToIndex({ index, animated: false, viewPosition: 0.4 });
    },
  };
}
