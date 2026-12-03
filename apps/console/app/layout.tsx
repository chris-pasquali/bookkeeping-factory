import type { Metadata } from "next";
import "./globals.css";

export const metadata: Metadata = {
  title: "Bookkeeping Factory — Review",
  description: "Keyboard-first operator review console",
};

export default function RootLayout({ children }: { children: React.ReactNode }) {
  return (
    <html lang="en-AU">
      <body>
        <header className="topbar">
          <div className="brand">Bookkeeping Factory</div>
          <div className="hint">j/k move · x/space select · e edit · r reject · Cmd/Ctrl+Enter approve · Esc clear</div>
        </header>
        <main>{children}</main>
      </body>
    </html>
  );
}
