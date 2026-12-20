import { NavLink } from 'react-router-dom';
import { useContext, useState } from 'react';
import { AuthContext } from '../App.jsx';
import { api } from '../api.js';

const LINKS = [
  { to: '/', label: 'Dashboard' },
  { to: '/channels', label: 'Channels' },
  { to: '/queue', label: 'Queue' },
  { to: '/history', label: 'History' },
];

function ThemeToggle() {
  const [dark, setDark] = useState(() =>
    document.documentElement.classList.contains('dark'),
  );
  const toggle = () => {
    const next = !dark;
    setDark(next);
    document.documentElement.classList.toggle('dark', next);
    try {
      localStorage.setItem('tubarr-theme', next ? 'dark' : 'light');
    } catch (e) {
      // Private browsing: theme just won't persist.
    }
  };
  return (
    <button
      onClick={toggle}
      className="border-2 border-cream/40 px-3 py-1 text-[11px] font-bold uppercase tracking-caps text-cream/70 transition-colors hover:border-red hover:text-red"
      title="Toggle dark mode"
    >
      {dark ? 'Light' : 'Dark'}
    </button>
  );
}

export default function Layout({ children }) {
  const { setUser } = useContext(AuthContext);

  const logout = async () => {
    await api.logout().catch(() => {});
    setUser(null);
  };

  return (
    <div className="min-h-screen">
      <header className="border-b-4 border-red bg-ink text-cream">
        <div className="mx-auto flex h-16 max-w-6xl items-center justify-between px-6">
          <div className="flex items-center gap-3">
            <span className="inline-block h-4 w-4 rotate-45 bg-red" />
            <h1 className="text-2xl font-extrabold uppercase tracking-tightest">
              Tubarr
            </h1>
          </div>
          <nav className="flex items-center gap-6">
            {LINKS.map((link) => (
              <NavLink
                key={link.to}
                to={link.to}
                end={link.to === '/'}
                className={({ isActive }) =>
                  `border-b-2 pb-0.5 text-[11px] font-bold uppercase tracking-caps ${
                    isActive
                      ? 'border-red text-red'
                      : 'border-transparent text-cream/70 hover:text-cream'
                  }`
                }
              >
                {link.label}
              </NavLink>
            ))}
            <ThemeToggle />
            <button
              onClick={logout}
              className="border-2 border-cream/40 px-3 py-1 text-[11px] font-bold uppercase tracking-caps text-cream/70 transition-colors hover:border-red hover:text-red"
            >
              Logout
            </button>
          </nav>
        </div>
      </header>
      <main className="mx-auto max-w-6xl px-6 py-10">{children}</main>
    </div>
  );
}
