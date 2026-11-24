"use client";

import { useCallback, useEffect, useMemo, useRef, useState } from "react";

type CheckResult = {
  check_id: string;
  verdict: string;
  detail?: string;
  computed?: Record<string, unknown>;
};

type Item = {
  id: string;
  case_id: string;
  client_id: string;
  source_ref?: string;
  source_text?: string;
  extraction: Record<string, unknown>;
  check_results: CheckResult[];
  status: string;
  confidence: number;
  review_seconds?: number;
};

const API = process.env.NEXT_PUBLIC_FACTORY_API_URL || "http://127.0.0.1:8080";

export default function ReviewPage() {
  const [items, setItems] = useState<Item[]>([]);
  const [selected, setSelected] = useState(0);
  const [checked, setChecked] = useState<Record<string, boolean>>({});
  const [attest, setAttest] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [status, setStatus] = useState<string>("");
  const openedAt = useRef<number>(Date.now());

  const load = useCallback(async () => {
    try {
      const res = await fetch(`${API}/api/items`);
      if (!res.ok) throw new Error(`API ${res.status}`);
      const data = (await res.json()) as Item[];
      // Exceptions (blocked / failed checks) first.
      data.sort((a, b) => {
        const af = a.check_results?.some((c) => c.verdict === "FAIL") ? 0 : 1;
        const bf = b.check_results?.some((c) => c.verdict === "FAIL") ? 0 : 1;
        if (af !== bf) return af - bf;
        return a.id.localeCompare(b.id);
      });
      setItems(data);
      setError(null);
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e));
    }
  }, []);

  useEffect(() => {
    load();
  }, [load]);

  useEffect(() => {
    openedAt.current = Date.now();
  }, [selected, items]);

  const current = items[selected];

  const selectedIds = useMemo(
    () => Object.entries(checked).filter(([, v]) => v).map(([k]) => k),
    [checked],
  );

  const recordTiming = useCallback(async (item: Item) => {
    const seconds = (Date.now() - openedAt.current) / 1000;
    await fetch(`${API}/api/items/${item.id}/timing`, {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ seconds, reviewer_id: "operator" }),
    });
  }, []);

  const approve = useCallback(async () => {
    if (!attest || selectedIds.length === 0) return;
    const clientID = items.find((i) => i.id === selectedIds[0])?.client_id;
    if (!clientID) return;
    if (current) await recordTiming(current);
    const res = await fetch(`${API}/api/approve`, {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({
        client_id: clientID,
        item_ids: selectedIds,
        approver_id: "operator",
        note: "batch approve from console",
        attest: true,
      }),
    });
    if (!res.ok) {
      setError(await res.text());
      return;
    }
    setStatus(`Approved ${selectedIds.length} item(s)`);
    setChecked({});
    setAttest(false);
    await load();
  }, [attest, selectedIds, items, current, recordTiming, load]);

  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (e.target instanceof HTMLInputElement || e.target instanceof HTMLTextAreaElement) return;
      if (e.key === "j") {
        setSelected((s) => Math.min(s + 1, Math.max(items.length - 1, 0)));
      } else if (e.key === "k") {
        setSelected((s) => Math.max(s - 1, 0));
      } else if (e.key === "a" && !e.metaKey && !e.ctrlKey) {
        if (current) {
          setChecked((c) => ({ ...c, [current.id]: !c[current.id] }));
        }
      } else if (e.key === "Enter" && (e.metaKey || e.ctrlKey)) {
        void approve();
      } else if (e.key === "Escape") {
        setChecked({});
        setAttest(false);
      } else if (e.key === "r") {
        void load();
      }
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [items, current, approve, load]);

  return (
    <div className="layout">
      <section className="panel">
        <h2>Review queue ({items.length})</h2>
        {error && <div className="empty">API error: {error}. Start with `make run-api`.</div>}
        {!error && items.length === 0 && (
          <div className="empty">
            No items yet. Run `make generate && make scorecard` or ingest via the API / `factory load`.
          </div>
        )}
        <ul className="list" role="listbox" aria-label="Review items">
          {items.map((it, idx) => {
            const failed = it.check_results?.filter((c) => c.verdict === "FAIL") ?? [];
            return (
              <li
                key={it.id}
                role="option"
                aria-selected={idx === selected}
                onClick={() => setSelected(idx)}
              >
                <div>
                  <input
                    type="checkbox"
                    checked={!!checked[it.id]}
                    onChange={(e) =>
                      setChecked((c) => ({ ...c, [it.id]: e.target.checked }))
                    }
                    onClick={(e) => e.stopPropagation()}
                    aria-label={`Select ${it.id}`}
                  />{" "}
                  {(it.extraction?.supplier_name as string) || it.id}
                </div>
                <div className="meta">
                  <span className={`badge ${failed.length ? "fail" : "pass"}`}>
                    {failed.length ? `${failed.length} fail` : "pass"}
                  </span>
                  <span className="badge">{it.status}</span>
                  {it.client_id.slice(-3)} · conf {(it.confidence || 0).toFixed(2)}
                </div>
              </li>
            );
          })}
        </ul>
      </section>

      <section className="panel">
        <h2>Item detail</h2>
        {!current ? (
          <div className="empty">Select an item</div>
        ) : (
          <div className="detail">
            <div className="actions">
              <label className="attest">
                <input
                  type="checkbox"
                  checked={attest}
                  onChange={(e) => setAttest(e.target.checked)}
                />
                I attest I reviewed the rendered payload
              </label>
              <button
                className="primary"
                disabled={!attest || selectedIds.length === 0}
                onClick={() => void approve()}
              >
                Batch approve ({selectedIds.length})
              </button>
              <button onClick={() => void load()}>Refresh</button>
              <span className="timing">
                {current.review_seconds
                  ? `last review ${current.review_seconds.toFixed(1)}s`
                  : "timing from open→approve"}
              </span>
              {status && <span className="timing">{status}</span>}
            </div>

            <div>
              <strong>Checks</strong>
              <div style={{ marginTop: "0.4rem" }}>
                {(current.check_results || []).map((c) => (
                  <div key={c.check_id} style={{ marginBottom: "0.35rem" }}>
                    <span className={`badge ${c.verdict === "FAIL" ? "fail" : "pass"}`}>
                      {c.check_id} {c.verdict}
                    </span>
                    {c.detail && <span className="meta"> {c.detail}</span>}
                  </div>
                ))}
              </div>
            </div>

            <div>
              <strong>Extraction</strong>
              <pre>{JSON.stringify(current.extraction, null, 2)}</pre>
            </div>

            <div>
              <strong>Source</strong>
              <div className="meta">{current.source_ref}</div>
              <pre>{current.source_text || "(no text)"}</pre>
            </div>
          </div>
        )}
      </section>
    </div>
  );
}
