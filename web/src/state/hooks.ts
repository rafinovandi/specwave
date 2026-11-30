import { useEffect, useState } from 'preact/hooks';
import type { Observable } from './observable';
import type { Store } from './store';
import type { State } from './types';

/** The store's state, re-rendering the component at most once per animation frame. */
export function useStoreState(store: Store): State {
  const [state, setState] = useState(store.getState());
  useEffect(() => {
    setState(store.getState());
    return store.subscribe(setState);
  }, [store]);
  return state;
}

/** An observable's value, re-rendering the component when it changes. */
export function useObservable<T>(source: Observable<T>): T {
  const [value, setValue] = useState(source.get());
  useEffect(() => {
    setValue(source.get());
    return source.subscribe(setValue);
  }, [source]);
  return value;
}
