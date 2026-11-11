import { useEffect, useState } from "react";

export function useData<T>(load: () => Promise<T>, deps: unknown[] = []) {
  const [data, setData] = useState<T>();
  const [error, setError] = useState("");
  const [version, reload] = useState(0);
  useEffect(() => {
    let alive = true;
    setData(undefined);
    setError("");
    load()
      .then((d) => {
        if (alive) setData(d);
      })
      .catch((e) => {
        if (alive) setError(e.message);
      });
    return () => {
      alive = false;
    };
  }, [...deps, version]);
  return { data, error, reload: () => reload((v) => v + 1) };
}
