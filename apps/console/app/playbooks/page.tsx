"use client";

import { useCallback, useEffect, useMemo, useState } from "react";
import { preferredPeriodId } from "./preferred-period";

type Client = { id: string; name: string };
type Item = {
  id: string;
  client_id: string;
  extraction: {
    supplier_name?: string;
    invoice_number?: string;
    issue_date?: string;
    total_inc_gst?: string;
  };
};
type Source = { title: string; url: string; used_for?: string };
type Choice = { id: string; label: string };
type Evidence = Record<string, unknown>;
type Step = {
  id: string;
  question: string;
  resolution: "deterministic" | "human";
  check_id?: string;
  confirmation_required?: boolean;
  choices?: Choice[];
  outcome?: string;
  detail?: string;
  evidence?: Evidence;
  recorded?: {
    outcome: string;
    playbook_version: string;
    agent_name?: string;
    hash?: string;
    at?: string;
  };
};
type PlaybookSummary = {
  id: string;
  title: string;
  version: string;
  effective_from: string;
  scope: "item" | "bas_period";
  boundary: string;
  sources?: Source[];
};
type Period = { id: string; label: string; start: string; end: string; item_count?: number };
type Preview = {
  playbook: PlaybookSummary & { steps?: Step[] };
  period: Period;
  subject_id: string;
  steps: Step[];
  complete: boolean;
};
type Mode = "item" | "bas_period";
type DeterministicOutcome = "ruled_out" | "present" | "blocked";

const API = process.env.NEXT_PUBLIC_FACTORY_API_URL || "http://127.0.0.1:8080";
const API_TOKEN = process.env.NEXT_PUBLIC_FACTORY_API_TOKEN || "";

function apiHeaders(jsonBody: boolean): HeadersInit {
  const headers: Record<string, string> = {};
  if (jsonBody) headers["Content-Type"] = "application/json";
  if (API_TOKEN) headers.Authorization = `Bearer ${API_TOKEN}`;
  return headers;
}

function aud(raw: unknown): string {
  if (raw == null || raw === "") return "—";
  const n = Number(String(raw).replace(/[^0-9.-]/g, ""));
  if (!Number.isFinite(n)) return String(raw);
  return new Intl.NumberFormat("en-AU", { style: "currency", currency: "AUD" }).format(n);
}

function auDate(iso: string): string {
  const m = /^(\d{4})-(\d{2})-(\d{2})/.exec(iso.trim());
  if (!m) return iso;
  const d = new Date(Date.UTC(Number(m[1]), Number(m[2]) - 1, Number(m[3])));
  return new Intl.DateTimeFormat("en-AU", {
    day: "numeric",
    month: "short",
    year: "numeric",
    timeZone: "UTC",
  }).format(d);
}

function auDateTime(iso: string): string {
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return iso;
  return new Intl.DateTimeFormat("en-AU", {
    day: "numeric",
    month: "short",
    year: "numeric",
    hour: "numeric",
    minute: "2-digit",
    timeZone: "Australia/Sydney",
    timeZoneName: "short",
  }).format(d);
}

function modeLabel(mode: Mode): string {
  switch (mode) {
    case "item":
      return "Per item";
    case "bas_period":
      return "Per BAS period";
    default: {
      const neverMode: never = mode;
      return neverMode;
    }
  }
}

function isDeterministic(outcome: string): outcome is DeterministicOutcome {
  return outcome === "ruled_out" || outcome === "present" || outcome === "blocked";
}

function deterministicLabel(outcome: DeterministicOutcome): string {
  switch (outcome) {
    case "ruled_out":
      return "Ruled out";
    case "present":
      return "Present";
    case "blocked":
      return "Needs data";
    default: {
      const neverOutcome: never = outcome;
      return neverOutcome;
    }
  }
}

function shownOutcome(step: Step, outcome: string): string {
  const choice = step.choices?.find((row) => row.id === outcome);
  if (choice) return choice.label;
  if (isDeterministic(outcome)) return deterministicLabel(outcome);
  if (outcome === "") return "Confirmation required";
  return outcome;
}

export default function PlaybooksPage() {
  const [clients, setClients] = useState<Client[]>([]);
  const [items, setItems] = useState<Item[]>([]);
  const [books, setBooks] = useState<PlaybookSummary[]>([]);
  const [periods, setPeriods] = useState<Period[]>([]);
  const [mode, setMode] = useState<Mode>("item");
  const [clientID, setClientID] = useState("");
  const [periodID, setPeriodID] = useState("");
  const [itemID, setItemID] = useState("");
  const [agentName, setAgentName] = useState("");
  const [tpb, setTpb] = useState("");
  const [attested, setAttested] = useState(false);
  const [choice, setChoice] = useState("");
  const [note, setNote] = useState("");
  const [preview, setPreview] = useState<Preview | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [status, setStatus] = useState("");
  const [busy, setBusy] = useState(false);

  const book = books.find((row) => row.scope === mode) ?? null;

  const loadQueue = useCallback(async () => {
    try {
      const [itemRes, clientRes, bookRes] = await Promise.all([
        fetch(`${API}/api/items`, { headers: apiHeaders(false) }),
        fetch(`${API}/api/clients`, { headers: apiHeaders(false) }),
        fetch(`${API}/api/playbooks`, { headers: apiHeaders(false) }),
      ]);
      if (!itemRes.ok || !bookRes.ok) throw new Error(`API ${itemRes.status}`);
      setItems((await itemRes.json()) as Item[]);
      if (clientRes.ok) setClients((await clientRes.json()) as Client[]);
      setBooks((await bookRes.json()) as PlaybookSummary[]);
      setError(null);
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err));
    }
  }, []);

  useEffect(() => {
    void loadQueue();
  }, [loadQueue]);

  useEffect(() => {
    if (!clientID) {
      setPeriods([]);
      return;
    }
    void fetch(`${API}/api/playbooks/periods?client_id=${encodeURIComponent(clientID)}`, {
      headers: apiHeaders(false),
    })
      .then((res) => (res.ok ? res.json() : []))
      .then((rows: Period[]) => setPeriods(rows))
      .catch(() => setPeriods([]));
  }, [clientID]);

  useEffect(() => {
    if (periods.length === 0) return;
    if (!periods.some((period) => period.id === periodID)) {
      setPeriodID(preferredPeriodId(periods));
    }
  }, [periods, periodID]);

  const clientItems = useMemo(
    () =>
      items
        .filter((it) => it.client_id === clientID)
        .slice()
        .sort((a, b) => (a.extraction.invoice_number ?? "").localeCompare(b.extraction.invoice_number ?? "")),
    [items, clientID],
  );

  const ready = Boolean(book && clientID && periodID && (mode === "bas_period" || itemID));

  const refreshPreview = useCallback(async () => {
    if (!book || !ready) {
      setPreview(null);
      return;
    }
    const res = await fetch(`${API}/api/playbooks/${book.id}/preview`, {
      method: "POST",
      headers: apiHeaders(true),
      body: JSON.stringify({
        client_id: clientID,
        item_id: mode === "item" ? itemID : "",
        period_id: periodID,
      }),
    });
    if (!res.ok) {
      setPreview(null);
      setError((await res.text()).trim());
      return;
    }
    setPreview((await res.json()) as Preview);
    setError(null);
  }, [book, ready, clientID, itemID, mode, periodID]);

  useEffect(() => {
    void refreshPreview();
  }, [refreshPreview]);

  const steps = preview?.steps ?? [];
  const currentIndex = steps.findIndex((step) => !step.recorded);
  const current = currentIndex >= 0 ? steps[currentIndex] : undefined;
  const recordedCount = steps.filter((step) => step.recorded).length;
  const progressPct = steps.length === 0 ? 0 : Math.round((recordedCount / steps.length) * 100);
  const agentReady = attested && agentName.trim() !== "" && tpb.trim() !== "";

  const record = useCallback(async () => {
    if (!book || !current || !agentReady) {
      setError("Enter your name, a TPB registration, and tick the attestation. The role is registered agent.");
      return;
    }
    if (current.resolution === "human" && choice === "") {
      setError("Choose a confirmation before recording this step.");
      return;
    }
    setBusy(true);
    const res = await fetch(`${API}/api/playbooks/${book.id}/steps/${current.id}`, {
      method: "POST",
      headers: apiHeaders(true),
      body: JSON.stringify({
        client_id: clientID,
        item_id: mode === "item" ? itemID : "",
        period_id: periodID,
        agent_name: agentName.trim(),
        agent_role: "registered_agent",
        tpb_registration: tpb.trim(),
        attested: true,
        outcome: current.resolution === "human" ? choice : "",
        note: current.resolution === "human" ? note : "",
      }),
    });
    setBusy(false);
    if (!res.ok) {
      setError((await res.text()).trim());
      return;
    }
    const body = (await res.json()) as { complete?: boolean; provenance?: { record?: { playbook_version?: string } } };
    const version = body.provenance?.record?.playbook_version ?? book.version;
    setStatus(
      body.complete
        ? `Working paper complete. Playbook ${version}. A lodgement was not performed.`
        : `Recorded ${current.id}. Playbook ${version}.`,
    );
    setChoice("");
    setNote("");
    setError(null);
    await refreshPreview();
  }, [book, current, agentReady, choice, note, clientID, mode, itemID, periodID, agentName, tpb, refreshPreview]);

  return (
    <div>
      <div className="page-head">
        <div>
          <h1>GST & BAS Rule-out Playbooks</h1>
          <p>A registered agent records each step. This is a working paper, not a lodgement.</p>
        </div>
      </div>
    <div className="layout">
      <section className="panel">
        <h2>Playbook</h2>
        <div className="agent-card" style={{ margin: "0.85rem 1rem 0" }}>
          Role: registered agent. Enter your name, TPB registration, and attestation before recording a step.
        </div>
        <div className="filters">
          <label>
            Walk
            <select data-testid="playbook-mode" value={mode} onChange={(e) => setMode(e.target.value as Mode)}>
              <option value="item">{modeLabel("item")}</option>
              <option value="bas_period">{modeLabel("bas_period")}</option>
            </select>
          </label>
          <label>
            Client
            <select
              data-testid="playbook-client"
              value={clientID}
              onChange={(e) => {
                setClientID(e.target.value);
                setItemID("");
                setPreview(null);
              }}
            >
              <option value="">Choose a client</option>
              {clients.map((client) => (
                <option key={client.id} value={client.id}>
                  {client.name}
                </option>
              ))}
            </select>
          </label>
          <label>
            BAS period
            <select data-testid="playbook-period" value={periodID} onChange={(e) => setPeriodID(e.target.value)}>
              {periods.length === 0 && <option value="">No dated documents</option>}
              {periods.map((period) => (
                <option key={period.id} value={period.id}>
                  {period.label}
                  {period.item_count ? ` (${period.item_count})` : ""}
                </option>
              ))}
            </select>
          </label>
          {mode === "item" && (
            <label>
              Invoice
              <select data-testid="playbook-item" value={itemID} onChange={(e) => setItemID(e.target.value)}>
                <option value="">Choose an invoice</option>
                {clientItems.map((it) => (
                  <option key={it.id} value={it.id}>
                    {it.extraction.invoice_number || it.id}
                    {" · "}
                    {it.extraction.supplier_name || "Supplier"}
                    {" · "}
                    {aud(it.extraction.total_inc_gst)}
                  </option>
                ))}
              </select>
            </label>
          )}
        </div>
        <div className="filters">
          <label>
            Registered agent
            <input
              data-testid="playbook-agent"
              value={agentName}
              placeholder="Your name"
              onChange={(e) => setAgentName(e.target.value)}
            />
          </label>
          <label>
            TPB registration
            <input
              data-testid="playbook-tpb"
              value={tpb}
              placeholder="DEMO-000"
              onChange={(e) => setTpb(e.target.value)}
            />
          </label>
          <label className="attest">
            <input
              data-testid="playbook-attest"
              type="checkbox"
              checked={attested}
              onChange={(e) => setAttested(e.target.checked)}
            />
            I am the registered agent. I am recording this working paper, not a lodgement.
          </label>
        </div>
        {error && (
          <div className="banner" role="alert" data-testid="playbook-error">
            {error}
          </div>
        )}
        {!error && items.length === 0 && (
          <div className="empty">
            No items in this API yet. Start it with <code>make demo</code>, then open Playbooks.
          </div>
        )}
      </section>

      <section className="panel detail-panel">
        <div className="playbook-head">
          <h2>{book?.title ?? "GST and BAS rule-out"}</h2>
          {book && (
            <p className="meta" data-testid="playbook-version">
              Playbook {book.id} version {book.version}, effective {auDate(book.effective_from)}. Role: registered agent.
            </p>
          )}
          {steps.length > 0 && (
            <div>
              <div className="meta">
                {recordedCount} of {steps.length} steps recorded
              </div>
              <div className="progress" data-testid="playbook-progress" aria-valuemin={0} aria-valuemax={100} aria-valuenow={progressPct} role="progressbar">
                <span style={{ width: `${progressPct}%` }} />
              </div>
            </div>
          )}
          <div className="banner working" data-testid="playbook-banner">
            Working paper only. A registered agent records each step. Nothing on this screen is lodged, paid, or finalised.
          </div>
          {preview?.complete && (
            <div className="draft-note" data-testid="playbook-complete">
              Working paper complete for playbook {preview.playbook.version}. A lodgement was not performed.
            </div>
          )}
          {status && <p className="meta">{status}</p>}
        </div>
        <div className="detail" data-testid="playbook-steps">
          {!ready && <div className="empty">Choose a client, a BAS period, and an invoice for an item walk.</div>}
          {ready &&
            steps.map((step, index) => {
              const state = step.recorded ? "done" : index === currentIndex ? "current" : "later";
              const outcome = step.recorded?.outcome || step.outcome || "";
              const outcomeClass = isDeterministic(outcome) ? outcome : "";
              return (
                <article
                  key={step.id}
                  className={`step ${state} ${outcomeClass}`}
                  data-testid="playbook-step"
                  data-step={step.id}
                >
                  <div className="title">
                    {index + 1}. {shownOutcome(step, step.recorded ? step.recorded.outcome : step.resolution === "deterministic" ? outcome : "")}
                  </div>
                  <p>{step.question}</p>
                  {step.resolution === "deterministic" && step.detail && <p className="outcome">{step.detail}</p>}
                  {step.check_id && <div className="rule-id">{step.check_id}</div>}
                  {outcome && (
                    <span className={`badge ${outcome === "ruled_out" ? "pass" : outcome === "present" ? "fail" : outcome === "blocked" ? "warn" : "info"}`}>
                      {shownOutcome(step, outcome)}
                    </span>
                  )}
                  {step.recorded && (
                    <div className="meta">
                      Recorded {step.recorded.playbook_version}
                      {step.recorded.agent_name ? ` · ${step.recorded.agent_name}` : ""}
                      {step.recorded.at ? ` · ${auDateTime(step.recorded.at)}` : ""}
                      {step.recorded.hash ? ` · ${step.recorded.hash.slice(0, 12)}` : ""}
                    </div>
                  )}
                  {state === "current" && step.resolution === "human" && (
                    <div className="actions">
                      {(step.choices ?? []).map((row) => (
                        <label key={row.id} className="attest">
                          <input
                            type="radio"
                            name={step.id}
                            value={row.id}
                            checked={choice === row.id}
                            onChange={() => setChoice(row.id)}
                          />
                          {row.label}
                        </label>
                      ))}
                      <label className="grow">
                        Note
                        <input value={note} onChange={(e) => setNote(e.target.value)} placeholder="Optional" />
                      </label>
                    </div>
                  )}
                  {state === "current" && step.outcome !== "blocked" && (
                    <div className="actions">
                      <button
                        type="button"
                        className="primary"
                        data-testid="playbook-record"
                        disabled={!agentReady || busy || (step.resolution === "human" && choice === "")}
                        onClick={() => void record()}
                      >
                        {step.resolution === "human" ? "Record confirmation" : "Record this result"}
                      </button>
                    </div>
                  )}
                  {state === "current" && step.outcome === "blocked" && (
                    <p className="meta">This check cannot decide from the documents, so the walk stops here.</p>
                  )}
                </article>
              );
            })}
          {book?.sources && book.sources.length > 0 && (
            <details className="passes">
              <summary>ATO sources</summary>
              <ul className="sources">
                {book.sources.map((source) => (
                  <li key={source.url}>
                    <a href={source.url}>{source.title}</a>
                    {source.used_for ? ` — ${source.used_for}` : ""}
                  </li>
                ))}
              </ul>
            </details>
          )}
          {book && <p className="footer-note">{book.boundary}</p>}
        </div>
      </section>
    </div>
    </div>
  );
}
