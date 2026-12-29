"use client";

import { usePathname } from "next/navigation";

const LINKS = [
  { href: "/", label: "Invoice Queue" },
  { href: "/bas", label: "BAS Workflow" },
  { href: "/playbooks", label: "Rule-out Playbooks" },
] as const;

export function AppShell({ children }: { children: React.ReactNode }) {
  const pathname = usePathname();
  const role =
    pathname === "/playbooks"
      ? "Registered agent"
      : pathname === "/bas"
        ? "Operator or registered agent"
        : "Bookkeeper / operator";

  return (
    <div className="app-shell">
      <header className="topbar">
        <div className="brand-block">
          <a className="brand" href="/">
            <span className="brand-mark" aria-hidden="true">
              BF
            </span>
            Bookkeeping Factory
          </a>
          <nav className="nav" aria-label="Console">
            {LINKS.map((link) => {
              const active = pathname === link.href;
              return (
                <a key={link.href} href={link.href} aria-current={active ? "page" : undefined}>
                  {link.label}
                </a>
              );
            })}
          </nav>
        </div>
        <div className="topbar-meta">
          <span className="trust-pill">Lodgement-ready only · Xero draft bills</span>
          <span className="role-pill">{role}</span>
        </div>
        <div className="hint">j/k move · x/space select · e edit · r reject · Cmd/Ctrl+Enter approve · Esc clear</div>
      </header>
      <main>{children}</main>
    </div>
  );
}
