import { useContext, useEffect, useState } from 'react';
import { AuthContext } from '../App.jsx';
import { api } from '../api.js';
import { Button, ErrorNote, Field, Input } from '../components/ui.jsx';

export default function Login() {
  const { setUser } = useContext(AuthContext);
  const [mode, setMode] = useState('login');
  const [policy, setPolicy] = useState(null);
  const [username, setUsername] = useState('');
  const [password, setPassword] = useState('');
  const [error, setError] = useState('');
  const [busy, setBusy] = useState(false);

  useEffect(() => {
    api.policy().then(setPolicy).catch(() => setPolicy(null));
  }, []);

  const canRegister = policy && policy.open_registration;

  const submit = async (e) => {
    e.preventDefault();
    setBusy(true);
    setError('');
    try {
      const user =
        mode === 'login'
          ? await api.login(username, password)
          : await api.register(username, password);
      setUser(user);
    } catch (err) {
      setError(err.message);
    } finally {
      setBusy(false);
    }
  };

  return (
    <div className="flex min-h-screen items-center justify-center px-4">
      <div className="w-full max-w-sm">
        <div className="mb-8 text-center">
          <span className="mb-4 inline-block h-6 w-6 rotate-45 bg-red" />
          <h1 className="text-5xl font-extrabold uppercase tracking-tightest">
            Tubarr
          </h1>
          <p className="label-caps mt-2">YouTube archive control</p>
          <div className="mx-auto mt-4 h-1 w-24 -skew-x-12 bg-red" />
        </div>

        <div className="border-2 border-ink bg-paper p-6 shadow-brut">
          <p className="label-caps mb-4">
            {mode === 'login' ? 'Authentication' : 'Create account'}
          </p>
          <form onSubmit={submit} className="space-y-4">
            <Field label="Username">
              <Input
                value={username}
                onChange={(e) => setUsername(e.target.value)}
                autoComplete="username"
                required
              />
            </Field>
            <Field label="Password">
              <Input
                type="password"
                value={password}
                onChange={(e) => setPassword(e.target.value)}
                autoComplete={mode === 'login' ? 'current-password' : 'new-password'}
                required
              />
            </Field>
            <ErrorNote>{error}</ErrorNote>
            <Button type="submit" disabled={busy} className="w-full">
              {mode === 'login' ? 'Log in' : 'Register'}
            </Button>
          </form>

          {canRegister && (
            <button
              onClick={() => {
                setMode(mode === 'login' ? 'register' : 'login');
                setError('');
              }}
              className="mt-4 w-full text-center text-[11px] font-bold uppercase tracking-caps text-smoke hover:text-red"
            >
              {mode === 'login'
                ? 'Need an account? Register'
                : 'Have an account? Log in'}
            </button>
          )}
        </div>
      </div>
    </div>
  );
}
