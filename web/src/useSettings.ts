import { useEffect, useState } from "react";
import { api, errorMessage, type Settings } from "./api";
export function useSettings() {
  const [saved, setSaved] = useState<Settings>();
  const [draft, setDraft] = useState<Settings>();
  const [error, setError] = useState("");
  const [saving, setSaving] = useState(false);

  async function reload() {
    try {
      setSaved(await api<Settings>("settings"));
      setDraft(undefined);
      setError("");
    } catch (e) {
      setError(errorMessage(e));
    }
  }
  useEffect(() => {
    void reload();
  }, []);
  useEffect(() => {
    if (draft || !saved) return;
    let active = true;
    const id = setInterval(async () => {
      try {
        const next = await api<Settings>("settings");
        if (active) {
          setSaved((s) => (s && s.Rev >= next.Rev ? s : next));
          setError("");
        }
      } catch (e) {
        if (active) setError(errorMessage(e));
      }
    }, 5000);
    return () => {
      active = false;
      clearInterval(id);
    };
  }, [draft, saved]);

  function change(patch: Partial<Settings>) {
    setDraft((d) => ({ ...(d ?? saved!), ...patch }));
  }
  useEffect(() => {
    if (!draft || saving || error) return;
    const timer = setTimeout(async () => {
      setSaving(true);
      try {
        const result = await api<Settings>("settings", {
          ...draft,
          Device: "Web",
        });
        setSaved(result);
        // Preserve edits made while this revision was in flight.
        setDraft((current) =>
          current === draft ? undefined : { ...current!, Rev: result.Rev },
        );
      } catch (e) {
        setError(errorMessage(e));
      } finally {
        setSaving(false);
      }
    }, 500);
    return () => clearTimeout(timer);
  }, [draft, saving, error]);

  return {
    settings: draft ?? saved,
    change,
    dirty: !!draft,
    error,
    reload,
    retry: () => setError(""),
    rev: saved?.Rev,
  };
}
