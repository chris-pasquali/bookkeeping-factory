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
      return "In Review";
    case "ready_for_signoff":
      return "Ready for Sign-off";
    case "lodgement_ready":
      return "Lodgement-Ready";
    default:
      return state;
  }
}

function nextStepCopy(state: string, role: string): string {
  switch (state) {
    case "draft":
      return "Next step: run BAS automation to assemble this period.";
    case "assembled":
      return "Next step: open review and clear any blockers.";
    case "in_review":
      return role === "registered_agent"
        ? "Next step: switch back to Operator to submit for sign-off, or wait for the bookkeeper."
        : "Next step: submit this workpaper for registered-agent sign-off.";
    case "ready_for_signoff":
      return role === "registered_agent"
        ? "Next step: attest and record registered-agent sign-off. This is not a lodgement."
        : "Next step: a registered agent must sign off. Switch role when they are ready.";
    case "lodgement_ready":
      return "This workpaper is lodgement-ready. Export the pack. Nothing here is lodged with the ATO.";
    default:
      return "Review the workpaper and follow the workflow.";
  }
}

function wholeDollars(n: number): string {
  return new Intl.NumberFormat("en-AU", { maximumFractionDigits: 0 }).format(n);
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
  const blockers = view?.readiness.findings.filter((finding) => finding.severity === "block") ?? [];
  const warnings = view?.readiness.findings.filter((finding) => finding.severity !== "block") ?? [];
  const stepIndex = view ? STEPS.indexOf(view.workflow.state) : -1;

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
      <div className="page-head">
        <div>
          <h1>BAS Workflow</h1>
          <p>Assemble a lodgement-ready workpaper. This screen does not lodge, pay, or finalise.</p>
        </div>
      </div>
      <section className="panel">
        <h2>BAS workpaper</h2>
        <p className="banner working" data-testid="bas-banner">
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
      {status && <p className="banner working">{status}</p>}

      {view && (
        <>
          <section className="panel">
            <h2>Workflow</h2>
            <ol className="stepper" data-testid="bas-stepper">
              {STEPS.map((step, index) => (
                <li
                  key={step}
                  data-active={view.workflow.state === step ? "true" : "false"}
                  data-done={stepIndex > index ? "true" : "false"}
                >
                  {stepLabel(step)}
                </li>
              ))}
            </ol>
            <p className="next-step" data-testid="bas-next-step">{nextStepCopy(view.workflow.state, role)}</p>
            <p className="meta">
              {view.assembly.client_name} · {view.assembly.period_label} · {view.assembly.gst_basis} basis · lodgement {view.assembly.lodgement}
            </p>
            <div className="actions" style={{ padding: "0 1rem 1rem" }}>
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
          </section>

          <section className="panel">
            <h2>BAS labels</h2>
            <div className="bas-boxes" data-testid="bas-labels">
              {view.assembly.labels.map((row) => (
                <button
                  key={row.id}
                  type="button"
                  className={`bas-box${row.id === "NET" ? " net" : ""}`}
                  data-selected={label === row.id ? "true" : "false"}
                  onClick={() => setLabel(row.id)}
                >
                  <div className="bas-box-id">{row.id} · {row.name}</div>
                  <div className="bas-box-amount money">{aud(row.exact)}</div>
                  <div className="meta">Exact cents reconciliation</div>
                  <span className="whole-badge">ATO box ${wholeDollars(row.whole_dollars)}</span>
                  <div className="meta">Variance {row.variance_cents} cents</div>
                </button>
              ))}
            </div>
          </section>

          <section className="panel" data-testid="bas-derivation">
            <h2>Checked derivation · {label}</h2>
            {derivation ? (
              <>
                <p className="meta">{derivation.formula}</p>
                <div className="derivations">
                  <table className="bas-table">
                    <thead>
                      <tr><th>Document</th><th>Party</th><th>Tax</th><th>Date</th><th>Total</th><th>GST</th><th>Included</th><th>Reason</th></tr>
                    </thead>
                    <tbody>
                      {derivation.contributions.map((row) => (
                        <tr key={`${row.doc_id}-${row.reason}`}>
                          <td className="invoice-no">{row.number || row.doc_id}</td>
                          <td>{row.party}</td>
                          <td>{row.tax_code}</td>
                          <td className="date">{row.date}</td>
                          <td className="money">{aud(row.total)}</td>
                          <td className="money">{aud(row.gst)}</td>
                          <td>{row.included ? "yes" : "no"}</td>
                          <td>{row.reason}</td>
                        </tr>
                      ))}
                    </tbody>
                  </table>
                </div>
              </>
            ) : (
              <p className="empty">Choose a label to drill into the contributing documents.</p>
            )}
          </section>

          <section className="panel">
            <h2>Readiness</h2>
            <p className="meta" data-testid="bas-readiness">
              {view.readiness.blockers} blocker(s) · {view.readiness.warnings} warning(s)
            </p>
            <div className="finding-group">
              <h3>Blockers (must resolve)</h3>
              <ul className="findings">
                {blockers.length === 0 && <li>No blockers.</li>}
                {blockers.map((finding) => (
                  <li key={finding.id} className="block">
                    <strong>Blocked</strong> · {finding.detail}
                    <button type="button" onClick={() => setFindingID(finding.id)}>Note</button>
                    {finding.doc_ids && finding.doc_ids.length > 0 ? (
                      <div className="meta">Items: {finding.doc_ids.join(", ")}</div>
                    ) : null}
                  </li>
                ))}
              </ul>
            </div>
            <div className="finding-group">
              <h3>Warnings (review notes)</h3>
              <ul className="findings">
                {warnings.length === 0 && <li>No warnings.</li>}
                {warnings.map((finding) => (
                  <li key={finding.id} className="warn">
                    <strong>Review</strong> · {finding.detail}
                    <button type="button" onClick={() => setFindingID(finding.id)}>Note</button>
                  </li>
                ))}
              </ul>
            </div>
            <div className="edit-grid" style={{ padding: "0 1rem 1rem" }}>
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
              <a href="/playbooks">Open rule-out playbook</a>
            </p>
          </section>

          <section className="panel">
            <h2>Registered Agent sign-off</h2>
            <div className="signoff-card">
              <div className="agent-card">
                Sign-off is reserved for the registered agent. It records a lodgement-ready workpaper. It is not a lodgement.
              </div>
              {view.workflow.signoff ? (
                <div className="draft-note">
                  Signed by {view.workflow.signoff.agent_name} · TPB {view.workflow.signoff.tpb_registration}
                </div>
              ) : null}
              {role === "registered_agent" ? (
                <div className="edit-grid">
                  <label>Agent name<input value={agentName} onChange={(e) => setAgentName(e.target.value)} /></label>
                  <label>TPB registration<input className="mono" value={tpb} onChange={(e) => setTpb(e.target.value)} /></label>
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
              ) : (
                <p className="meta">Switch Role to Registered agent when the named agent is ready to attest.</p>
              )}
            </div>
          </section>

          <section className="panel">
            <h2>Export Workpaper Pack</h2>
            <div className="export-card">
              <p className="meta">Download the lodgement-ready pack for the registered agent. Nothing is sent to the ATO.</p>
              <div className="export-actions">
                <a className="primary-link" data-testid="bas-export-json" href={`${API}/api/bas/export?client_id=${encodeURIComponent(clientID)}&period_id=${encodeURIComponent(periodID)}&format=json`}>JSON</a>
                <a data-testid="bas-export-csv" href={`${API}/api/bas/export?client_id=${encodeURIComponent(clientID)}&period_id=${encodeURIComponent(periodID)}&format=csv`}>CSV</a>
                <a data-testid="bas-export-html" href={`${API}/api/bas/export?client_id=${encodeURIComponent(clientID)}&period_id=${encodeURIComponent(periodID)}&format=html`}>Printable HTML</a>
              </div>
            </div>
          </section>

          <section className="panel">
            <h2>Provenance</h2>
            <ul className="findings" data-testid="bas-provenance">
              {(view.provenance ?? []).map((row) => (
                <li key={row.hash}>
                  {String(row.record.event ?? "event")} · <span className="hash">{row.hash.slice(0, 12)}</span> · <span className="date">{row.created_at}</span>
                </li>
              ))}
            </ul>
          </section>
        </>
      )}
    </div>
  );
}
