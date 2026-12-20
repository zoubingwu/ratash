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

// The native List owns geometry. Retain the first page plus a sliding three-page window.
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
  let size = 1;
  let inFlight = new Set<number>();

  function load(index: number) {
    const start = Math.floor(index / size) * size;
    if (start < 0 || start >= length() || cache().has(start) || inFlight.has(start) || inFlight.size >= 3)
      return;
    const token = sequence;
    inFlight.add(start);
    void fetch(start, false)
      .then((page) => {
        if (sequence !== token || Math.abs(start - first) > size) return;
        cache.update((current) => {
          const next = new Map(current);
          for (const offset of current.keys()) if (Math.abs(offset - first) > size) next.delete(offset);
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
        if (!error() && Math.abs(start - first) > size) move(first);
      });
  }
  function move(index: number) {
    first = Math.floor(index / size) * size;
    load(first);
    load(first + size);
    if (first) load(first - size);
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
          const offset = reset || first >= result.total ? 0 : first;
          const visible = offset ? await fetch(offset, false) : result;
          if (token !== sequence) return;
          priorKey = request;
          size = Math.max(1, result.rows.length);
          if (reset || first >= result.total) {
            first = 0;
            list?.scrollTo({ y: 0, animated: false });
          }
          batch(() => {
            cache.set(new Map([[offset, visible.rows]]));
            head.set(result);
            error.set("");
            loading.set(false);
            refreshing.set(false);
          });
          move(first);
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
      const index = event.viewableItems[0]?.index;
      if (index !== undefined) untracked(() => move(index));
    },
    scroll: (index: number) => {
      move(index);
      list?.scrollToIndex({ index, animated: false, viewPosition: 0.4 });
    },
  };
}
