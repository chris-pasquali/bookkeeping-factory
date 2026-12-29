"use client";

import { useCallback, useEffect, useMemo, useState } from "react";
import { preferredBASPeriodId } from "./preferred-period";

type Client = { id: string; name: string; gst_basis?: string; gst_cycle?: string };
type Period = { id: string; label: string; kind?: string; start: string; end: string; item_count?: number };
type Label = {
  id: string;
  name: string;
  exact: string;
  exact_cents: number;
  whole_dollars: number;
  variance_cents: number;
};
type Contribution = {
  doc_id: string;
  kind: string;
  number: string;
  party: string;
  tax_code: string;
  date: string;
  amount_ex_gst: string;
  gst: string;
  total: string;
  included: boolean;
  reason: string;
};
type Derivation = {
  label: string;
  formula: string;
  exact_cents: number;
  whole_dollars: number;
  variance_cents: number;
  contributions: Contribution[];
};
type Finding = { id: string; kind: string; severity: string; detail: string; doc_ids?: string[] };
type Workflow = {
  state: string;
  gst_basis?: string;
  assembly_hash?: string;
  exception_notes?: { finding_id: string; note: string; actor_role: string; at: string }[];
  signoff?: { agent_name: string; tpb_registration: string; at: string } | null;
};
type Provenance = { hash: string; prev_hash: string; created_at: string; record: Record<string, unknown> };
type View = {
  client: Client;
  periods: Period[];
  assembly: {
    client_name: string;
    period_label: string;
    gst_basis: string;
    labels: Label[];
    derivations: Record<string, Derivation>;
    payroll_used: boolean;
    lodgement: string;
  };
  readiness: { findings: Finding[]; blockers: number; warnings: number; ready: boolean };
  workflow: Workflow;
  playbook: { id: string; complete: boolean; href: string; detail: string };
  provenance: Provenance[];
  banner: string;
};

const API = process.env.NEXT_PUBLIC_FACTORY_API_URL || "http://127.0.0.1:8080";
const API_TOKEN = process.env.NEXT_PUBLIC_FACTORY_API_TOKEN || "";
const STEPS = ["draft", "assembled", "in_review", "ready_for_signoff", "lodgement_ready"];

function apiHeaders(jsonBody: boolean): HeadersInit {
  const headers: Record<string, string> = {};
  if (jsonBody) headers["Content-Type"] = "application/json";
  if (API_TOKEN) headers.Authorization = `Bearer ${API_TOKEN}`;
  return headers;
}

function aud(raw: string): string {
  const n = Number(raw);
  if (!Number.isFinite(n)) return raw;
  return new Intl.NumberFormat("en-AU", { style: "currency", currency: "AUD" }).format(n);
}

function stepLabel(state: string): string {
  switch (state) {
    case "draft":
      return "Draft";
    case "assembled":
      return "Assembled";
    case "in_review":
      return "In review";
    case "ready_for_signoff":
      return "Ready for sign-off";
    case "lodgement_ready":
      return "Lodgement-ready workpaper";
    default:
      return state;
  }
}

export default function BASPage() {
  const [clients, setClients] = useState<Client[]>([]);
  const [clientID, setClientID] = useState("");
  const [periods, setPeriods] = useState<Period[]>([]);
  const [periodID, setPeriodID] = useState("");
  const [role, setRole] = useState("operator");
  const [agentName, setAgentName] = useState("Demo Agent");
  const [tpb, setTpb] = useState("DEMO-000");
  const [attested, setAttested] = useState(false);
  const [view, setView] = useState<View | null>(null);
  const [label, setLabel] = useState("G1");
  const [note, setNote] = useState("");
  const [findingID, setFindingID] = useState("");
  const [error, setError] = useState<string | null>(null);
  const [status, setStatus] = useState("");
  const [busy, setBusy] = useState(false);

  const loadClients = useCallback(async () => {
    const res = await fetch(`${API}/api/clients`, { headers: apiHeaders(false) });
    if (!res.ok) throw new Error(await res.text());
    const rows = (await res.json()) as Client[];
    setClients(rows);
    if (!clientID && rows[0]) setClientID(rows[0].id);
  }, [clientID]);

  const loadPeriods = useCallback(async (id: string) => {
    const res = await fetch(`${API}/api/bas/periods?client_id=${encodeURIComponent(id)}`, { headers: apiHeaders(false) });
    if (!res.ok) throw new Error(await res.text());
    const rows = (await res.json()) as Period[];
    setPeriods(rows ?? []);
    const preferred = preferredBASPeriodId(rows ?? []);
    setPeriodID((current) => (current && (rows ?? []).some((row) => row.id === current) ? current : preferred));
  }, []);

  const loadView = useCallback(async (cid: string, pid: string) => {
    if (!cid || !pid) return;
    const res = await fetch(
      `${API}/api/bas?client_id=${encodeURIComponent(cid)}&period_id=${encodeURIComponent(pid)}`,
      { headers: apiHeaders(false) },
    );
    if (!res.ok) throw new Error(await res.text());
    setView((await res.json()) as View);
  }, []);

  useEffect(() => {
    loadClients().catch((err: Error) => setError(err.message));
  }, [loadClients]);

  useEffect(() => {
    if (!clientID) return;
    loadPeriods(clientID).catch((err: Error) => setError(err.message));
  }, [clientID, loadPeriods]);

  useEffect(() => {
    if (!clientID || !periodID) return;
    loadView(clientID, periodID).catch((err: Error) => setError(err.message));
  }, [clientID, periodID, loadView]);

  const derivation = useMemo(() => view?.assembly.derivations?.[label], [view, label]);

  async function post(path: string, body: Record<string, unknown>) {
    setBusy(true);
    setError(null);
    const res = await fetch(`${API}${path}`, {
      method: "POST",
      headers: apiHeaders(true),
      body: JSON.stringify(body),
    });
    setBusy(false);
    if (!res.ok) {
      setError((await res.text()).trim());
      return;
    }
    setView((await res.json()) as View);
  }

  const actor = {
    client_id: clientID,
    period_id: periodID,
    actor_id: role === "registered_agent" ? "registered-agent" : "operator",
    actor_role: role,
    actor_name: role === "registered_agent" ? agentName : "Operator",
  };

  return (
    <div className="bas-page">
      <section className="panel">
        <h2>BAS workpaper</h2>
        <p className="banner" data-testid="bas-banner">
          Lodgement-ready workpaper only. This screen does not lodge, pay, or finalise. Nothing here is lodged with the ATO.
        </p>
        <div className="filters">
          <label>
            Client
            <select data-testid="bas-client" value={clientID} onChange={(e) => { setClientID(e.target.value); setPeriodID(""); }}>
              {clients.map((client) => (
                <option key={client.id} value={client.id}>{client.name}</option>
              ))}
            </select>
          </label>
          <label>
            BAS period
            <select data-testid="bas-period" value={periodID} onChange={(e) => setPeriodID(e.target.value)}>
              {periods.map((period) => (
                <option key={period.id} value={period.id}>
                  {period.label}{period.item_count ? ` (${period.item_count})` : ""}
                </option>
              ))}
            </select>
          </label>
          <label>
            Role
            <select data-testid="bas-role" value={role} onChange={(e) => setRole(e.target.value)}>
              <option value="operator">Operator / bookkeeper</option>
              <option value="registered_agent">Registered agent</option>
            </select>
          </label>
          <button
            className="primary"
            data-testid="bas-assemble"
            disabled={busy || !clientID || !periodID}
            onClick={() => post("/api/bas/assemble", { ...actor, gst_basis: view?.client.gst_basis })}
          >
            Run BAS automation / Refresh
          </button>
        </div>
      </section>

      {error && <p className="banner fail-banner">{error}</p>}
      {status && <p className="banner">{status}</p>}

      {view && (
        <>
          <section className="panel">
            <h2>Workflow</h2>
            <ol className="stepper" data-testid="bas-stepper">
              {STEPS.map((step) => (
                <li key={step} data-active={view.workflow.state === step ? "true" : "false"}>
                  {stepLabel(step)}
                </li>
              ))}
            </ol>
            <p className="meta">
              {view.assembly.client_name} · {view.assembly.period_label} · {view.assembly.gst_basis} basis · lodgement {view.assembly.lodgement}
            </p>
            <div className="actions">
              <button disabled={busy || role === "registered_agent"} onClick={() => post("/api/bas/review", actor)}>Open review</button>
              <button
                data-testid="bas-submit"
                disabled={busy || role === "registered_agent"}
                onClick={() => post("/api/bas/submit", actor)}
              >
                Submit for Sign-off
              </button>
              <button
                data-testid="bas-reopen"
                disabled={busy}
                onClick={() => post("/api/bas/reopen", { ...actor, reason: "Reviewer reopened the workpaper" })}
              >
                Reopen
              </button>
            </div>
            {role === "registered_agent" && (
              <div className="edit-grid">
                <label>Agent name<input value={agentName} onChange={(e) => setAgentName(e.target.value)} /></label>
                <label>TPB registration<input value={tpb} onChange={(e) => setTpb(e.target.value)} /></label>
                <label className="attest">
                  <input type="checkbox" checked={attested} onChange={(e) => setAttested(e.target.checked)} />
                  I am the registered agent. This is a lodgement-ready workpaper, not a lodgement.
                </label>
                <button
                  className="primary"
                  data-testid="bas-signoff"
                  disabled={busy || !attested}
                  onClick={() => post("/api/bas/signoff", { ...actor, tpb_registration: tpb, attested })}
                >
                  Registered Agent Sign-off
                </button>
              </div>
            )}
          </section>

          <section className="panel">
            <h2>Readiness</h2>
            <p className="meta" data-testid="bas-readiness">
              {view.readiness.blockers} blocker(s) · {view.readiness.warnings} warning(s)
            </p>
            <ul className="findings">
              {view.readiness.findings.map((finding) => (
                <li key={finding.id} className={finding.severity === "block" ? "block" : "warn"}>
                  <strong>{finding.severity}</strong> · {finding.detail}
                  <button type="button" onClick={() => setFindingID(finding.id)}>Note</button>
                </li>
              ))}
            </ul>
            <div className="edit-grid">
              <label className="grow">Exception note
                <input data-testid="bas-note" value={note} onChange={(e) => setNote(e.target.value)} />
              </label>
              <button
                disabled={busy || !findingID || !note.trim()}
                onClick={() => post("/api/bas/note", { ...actor, finding_id: findingID, note })}
              >
                Save note
              </button>
            </div>
            <p className="meta">
              Playbook {view.playbook.id}: {view.playbook.complete ? "complete" : "incomplete"} · {view.playbook.detail}{" "}
              <a href="/playbooks">Open bas-period-ruleout</a>
            </p>
          </section>

          <section className="panel">
            <h2>BAS labels</h2>
            <table className="bas-table" data-testid="bas-labels">
              <thead>
                <tr><th>Label</th><th>Name</th><th>Exact</th><th>Whole dollars</th><th>Variance cents</th></tr>
              </thead>
              <tbody>
                {view.assembly.labels.map((row) => (
                  <tr key={row.id} data-selected={label === row.id ? "true" : "false"} onClick={() => setLabel(row.id)}>
                    <td>{row.id}</td>
                    <td>{row.name}</td>
                    <td>{aud(row.exact)}</td>
                    <td>{row.whole_dollars}</td>
                    <td>{row.variance_cents}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          </section>

          <section className="panel" data-testid="bas-derivation">
            <h2>Checked derivation · {label}</h2>
            {derivation ? (
              <>
                <p className="meta">{derivation.formula}</p>
                <table className="bas-table">
                  <thead>
                    <tr><th>Document</th><th>Party</th><th>Tax</th><th>Date</th><th>Total</th><th>GST</th><th>Included</th><th>Reason</th></tr>
                  </thead>
                  <tbody>
                    {derivation.contributions.map((row) => (
                      <tr key={`${row.doc_id}-${row.reason}`}>
                        <td>{row.number || row.doc_id}</td>
                        <td>{row.party}</td>
                        <td>{row.tax_code}</td>
                        <td>{row.date}</td>
                        <td>{aud(row.total)}</td>
                        <td>{aud(row.gst)}</td>
                        <td>{row.included ? "yes" : "no"}</td>
                        <td>{row.reason}</td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              </>
            ) : (
              <p className="empty">Choose a label to drill into the contributing documents.</p>
            )}
          </section>

          <section className="panel">
            <h2>Workpaper export</h2>
            <div className="actions">
              <a data-testid="bas-export-json" href={`${API}/api/bas/export?client_id=${encodeURIComponent(clientID)}&period_id=${encodeURIComponent(periodID)}&format=json`}>JSON</a>
              <a data-testid="bas-export-csv" href={`${API}/api/bas/export?client_id=${encodeURIComponent(clientID)}&period_id=${encodeURIComponent(periodID)}&format=csv`}>CSV</a>
              <a data-testid="bas-export-html" href={`${API}/api/bas/export?client_id=${encodeURIComponent(clientID)}&period_id=${encodeURIComponent(periodID)}&format=html`}>Printable HTML</a>
            </div>
          </section>

          <section className="panel">
            <h2>Provenance</h2>
            <ul className="findings" data-testid="bas-provenance">
              {(view.provenance ?? []).map((row) => (
                <li key={row.hash}>
                  {String(row.record.event ?? "event")} · {row.hash.slice(0, 12)} · {row.created_at}
                </li>
              ))}
            </ul>
          </section>
        </>
      )}
    </div>
  );
}
