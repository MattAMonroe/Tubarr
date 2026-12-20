import { useCallback, useEffect, useState } from 'react';
import { api } from '../api.js';
import {
  Button,
  Card,
  ErrorNote,
  ProgressBar,
  SectionHead,
} from '../components/ui.jsx';

// DownloadingNow polls for the video(s) currently downloading and shows
// live progress. Separate from the queue list so refreshing the queue
// order never fights the poll.
function DownloadingNow() {
  const [items, setItems] = useState([]);

  const load = useCallback(() => {
    api
      .videos({ status: 'downloading', limit: '10' })
      .then((d) => setItems(d.items))
      .catch(() => {});
  }, []);

  useEffect(() => {
    load();
    const t = setInterval(load, 2000);
    return () => clearInterval(t);
  }, [load]);

  if (items.length === 0) return null;

  return (
    <Card className="mb-8">
      <p className="label-caps mb-3">Downloading now</p>
      <ul className="divide-y divide-ink/15">
        {items.map((v) => (
          <li key={v.id} className="py-2">
            <div className="flex items-center justify-between gap-3">
              <p className="truncate text-sm font-bold" title={v.title}>
                {v.title}
              </p>
              <span className="label-caps shrink-0">{v.channel_name}</span>
            </div>
            <div className="mt-2 flex items-center gap-3">
              <div className="flex-1">
                <ProgressBar value={v.progress} />
              </div>
              <span className="w-10 text-right text-xs font-bold">
                {v.progress || 0}%
              </span>
            </div>
          </li>
        ))}
      </ul>
    </Card>
  );
}

// Queue lists videos waiting to download in the exact order the worker
// will claim them. Reordering sends the full id list; the server turns
// position into priority.
export default function Queue() {
  const [items, setItems] = useState([]);
  const [total, setTotal] = useState(0);
  const [error, setError] = useState('');
  const [busy, setBusy] = useState(false);

  const load = useCallback(() => {
    api
      .videos({ status: 'queued', order: 'queue', limit: '500' })
      .then((d) => {
        setItems(d.items);
        setTotal(d.total);
        setError('');
      })
      .catch((e) => setError(e.message));
  }, []);

  useEffect(load, [load]);

  const act = async (next) => {
    setBusy(true);
    try {
      await api.setQueueOrder(next.map((v) => v.id));
      setItems(next);
      setError('');
    } catch (e) {
      setError(e.message);
      load();
    } finally {
      setBusy(false);
    }
  };

  const move = (index, delta) => {
    const target = index + delta;
    if (target < 0 || target >= items.length) return;
    const next = [...items];
    [next[index], next[target]] = [next[target], next[index]];
    act(next);
  };

  const remove = async (v) => {
    if (!confirm(`Remove "${v.title}" from the queue?`)) return;
    setBusy(true);
    try {
      await api.deleteVideo(v.id);
      setItems(items.filter((x) => x.id !== v.id));
      setTotal((t) => t - 1);
    } catch (e) {
      setError(e.message);
    } finally {
      setBusy(false);
    }
  };

  return (
    <div>
      <SectionHead
        index="03"
        kicker="Downloads"
        title="Queue"
        action={
          <Button variant="ghost" onClick={load} disabled={busy}>
            Refresh
          </Button>
        }
      />

      <p className="label-caps mb-4">
        {total} videos waiting · top of the list downloads first
      </p>

      <DownloadingNow />

      <ErrorNote>{error}</ErrorNote>

      <Card className="overflow-x-auto !p-0">
        <table className="w-full text-left text-sm">
          <thead>
            <tr className="border-b-2 border-ink">
              {['', '#', 'Title', 'Channel', 'Published', ''].map((h) => (
                <th key={h} className="label-caps px-4 py-3">
                  {h}
                </th>
              ))}
            </tr>
          </thead>
          <tbody className="divide-y divide-ink/15">
            {items.map((v, i) => (
              <tr key={v.id} className="align-top">
                <td className="px-4 py-3">
                  <div className="flex gap-1">
                    <button
                      disabled={busy || i === 0}
                      onClick={() => move(i, -1)}
                      className="border-2 border-ink px-2 text-xs font-bold disabled:opacity-30"
                      aria-label="Move up"
                    >
                      ↑
                    </button>
                    <button
                      disabled={busy || i === items.length - 1}
                      onClick={() => move(i, 1)}
                      className="border-2 border-ink px-2 text-xs font-bold disabled:opacity-30"
                      aria-label="Move down"
                    >
                      ↓
                    </button>
                  </div>
                </td>
                <td className="px-4 py-3 font-bold">{i + 1}</td>
                <td className="max-w-md px-4 py-3">
                  <p className="truncate font-bold" title={v.title}>
                    {v.title}
                  </p>
                </td>
                <td className="px-4 py-3">{v.channel_name}</td>
                <td className="px-4 py-3 text-xs text-smoke">
                  {v.published_at ? v.published_at.slice(0, 10) : '—'}
                </td>
                <td className="px-4 py-3">
                  <Button variant="danger" disabled={busy} onClick={() => remove(v)}>
                    ✕
                  </Button>
                </td>
              </tr>
            ))}
            {items.length === 0 && (
              <tr>
                <td colSpan={6} className="px-4 py-6 text-sm text-smoke">
                  The queue is empty.
                </td>
              </tr>
            )}
          </tbody>
        </table>
      </Card>
    </div>
  );
}