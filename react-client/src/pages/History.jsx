import { useCallback, useEffect, useState } from 'react';
import { api, formatTime } from '../api.js';
import ErrorLogModal from '../components/ErrorLogModal.jsx';
import {
  Button,
  Card,
  ErrorNote,
  ProgressBar,
  SectionHead,
  Select,
  StatusBadge,
  Input,
} from '../components/ui.jsx';

const REFRESH_MS = 5000;
const STATUSES = ['', 'queued', 'downloading', 'done', 'failed'];

function VideosTab() {
  const [data, setData] = useState({ items: [], total: 0 });
  const [status, setStatus] = useState('');
  const [q, setQ] = useState('');
  const [error, setError] = useState('');
  const [logVideo, setLogVideo] = useState(null);

  const load = useCallback(() => {
    const params = { limit: '100' };
    if (status) params.status = status;
    if (q) params.q = q;
    api
      .videos(params)
      .then((d) => {
        setData(d);
        setError('');
      })
      .catch((e) => setError(e.message));
  }, [status, q]);

  useEffect(() => {
    load();
    const t = setInterval(load, REFRESH_MS);
    return () => clearInterval(t);
  }, [load]);

  const act = async (fn) => {
    try {
      await fn();
      load();
    } catch (e) {
      setError(e.message);
    }
  };

  return (
    <div>
      <div className="mb-4 flex flex-wrap items-center gap-3">
        <Select value={status} onChange={(e) => setStatus(e.target.value)}>
          {STATUSES.map((s) => (
            <option key={s} value={s}>
              {s === '' ? 'All statuses' : s}
            </option>
          ))}
        </Select>
        <Input
          value={q}
          onChange={(e) => setQ(e.target.value)}
          placeholder="Search titles…"
          className="max-w-xs"
        />
        <span className="label-caps">{data.total} videos</span>
      </div>

      <Card className="overflow-x-auto !p-0">
        <table className="w-full text-left text-sm">
          <thead>
            <tr className="border-b-2 border-ink">
              {['#', 'Title', 'Channel', 'Playlist', 'Status', 'Downloaded', ''].map(
                (h) => (
                  <th key={h} className="label-caps px-4 py-3">
                    {h}
                  </th>
                ),
              )}
            </tr>
          </thead>
          <tbody className="divide-y divide-ink/15">
            {data.items.map((v) => (
              <tr key={v.id} className="align-top">
                <td className="px-4 py-3 font-bold">{v.position}</td>
                <td className="max-w-xs px-4 py-3">
                  <p className="truncate font-bold" title={v.title}>
                    {v.title}
                  </p>
                  {v.error && (
                    <button
                      type="button"
                      onClick={() => setLogVideo(v)}
                      className="mt-1 block w-full truncate text-left text-xs text-red hover:underline"
                      title="View full log"
                    >
                      {v.error}
                    </button>
                  )}
                  {v.status === 'downloading' && (
                    <div className="mt-2 max-w-[200px]">
                      <ProgressBar value={v.progress} />
                    </div>
                  )}
                </td>
                <td className="px-4 py-3">{v.channel_name}</td>
                <td className="px-4 py-3">{v.playlist_name || 'Uploads'}</td>
                <td className="px-4 py-3">
                  <StatusBadge status={v.status} />
                </td>
                <td className="px-4 py-3 text-xs text-smoke">
                  {formatTime(v.downloaded_at)}
                </td>
                <td className="px-4 py-3">
                  <div className="flex gap-2">
                    {v.status === 'failed' && (
                      <Button
                        variant="ghost"
                        onClick={() => act(() => api.retryVideo(v.id))}
                      >
                        Retry
                      </Button>
                    )}
                    {v.status !== 'downloading' && (
                      <Button
                        variant="danger"
                        onClick={() => {
                          if (confirm(`Delete "${v.title}" and its file?`)) {
                            act(() => api.deleteVideo(v.id));
                          }
                        }}
                      >
                        ✕
                      </Button>
                    )}
                  </div>
                </td>
              </tr>
            ))}
            {data.items.length === 0 && (
              <tr>
                <td colSpan={7} className="px-4 py-6 text-sm text-smoke">
                  No videos found.
                </td>
              </tr>
            )}
          </tbody>
        </table>
      </Card>
      <ErrorNote>{error}</ErrorNote>
      {logVideo && (
        <ErrorLogModal
          video={logVideo}
          onClose={() => setLogVideo(null)}
        />
      )}
    </div>
  );
}

function JobsTab() {
  const [jobs, setJobs] = useState([]);
  const [expanded, setExpanded] = useState(null);
  const [logs, setLogs] = useState([]);
  const [error, setError] = useState('');

  const load = useCallback(() => {
    api
      .jobs(50)
      .then((j) => {
        setJobs(j);
        setError('');
      })
      .catch((e) => setError(e.message));
  }, []);

  useEffect(() => {
    load();
    const t = setInterval(load, REFRESH_MS);
    return () => clearInterval(t);
  }, [load]);

  const toggle = async (id) => {
    if (expanded === id) {
      setExpanded(null);
      return;
    }
    setExpanded(id);
    try {
      const data = await api.job(id);
      setLogs(data.logs || []);
    } catch (e) {
      setError(e.message);
    }
  };

  return (
    <Card className="overflow-x-auto !p-0">
      <table className="w-full text-left text-sm">
        <thead>
          <tr className="border-b-2 border-ink">
            {['', 'Kind', 'Status', 'Progress', 'Started', 'Finished', 'Error'].map(
              (h) => (
                <th key={h} className="label-caps px-4 py-3">
                  {h}
                </th>
              ),
            )}
          </tr>
        </thead>
        <tbody className="divide-y divide-ink/15">
          {jobs.map((job) => (
            <tr key={job.id} className="align-top">
              <td className="px-4 py-3">
                <button
                  onClick={() => toggle(job.id)}
                  className="font-bold text-red"
                  aria-label="Toggle log"
                >
                  {expanded === job.id ? '−' : '+'}
                </button>
              </td>
              <td className="px-4 py-3 font-bold uppercase tracking-wide">
                {job.kind.replaceAll('_', ' ')}
              </td>
              <td className="px-4 py-3">
                <StatusBadge status={job.status} />
              </td>
              <td className="w-48 px-4 py-3">
                {job.status === 'running' ? (
                  <div>
                    <ProgressBar
                      value={job.progress}
                      indeterminate={job.progress < 0}
                    />
                    {job.detail && (
                      <p className="mt-1 truncate text-xs text-smoke" title={job.detail}>
                        {job.detail}
                      </p>
                    )}
                  </div>
                ) : job.status === 'done' ? (
                  <span className="text-xs text-smoke">{job.detail || 'done'}</span>
                ) : (
                  <span className="text-xs text-smoke">—</span>
                )}
              </td>
              <td className="px-4 py-3 text-xs text-smoke">
                {formatTime(job.started_at)}
              </td>
              <td className="px-4 py-3 text-xs text-smoke">
                {formatTime(job.finished_at)}
              </td>
              <td className="max-w-xs px-4 py-3">
                <p className="truncate text-xs text-red" title={job.error}>
                  {job.error}
                </p>
              </td>
              {expanded === job.id && (
                <tr>
                  <td colSpan={7} className="bg-cream px-4 py-3">
                    <pre className="whitespace-pre-wrap text-xs">
                      {logs
                        .map((l) => `[${l.ts}] ${l.level.toUpperCase()} ${l.message}`)
                        .join('\n') || 'No log lines.'}
                    </pre>
                  </td>
                </tr>
              )}
            </tr>
          ))}
          {jobs.length === 0 && (
            <tr>
              <td colSpan={7} className="px-4 py-6 text-sm text-smoke">
                No jobs yet.
              </td>
            </tr>
          )}
        </tbody>
      </table>
      <ErrorNote>{error}</ErrorNote>
    </Card>
  );
}

export default function History() {
  const [tab, setTab] = useState('videos');

  return (
    <div>
      <SectionHead index="04" kicker="Activity" title="History" />
      <div className="mb-6 flex gap-0 border-2 border-ink bg-paper shadow-brut-sm">
        {['videos', 'jobs'].map((t) => (
          <button
            key={t}
            onClick={() => setTab(t)}
            className={`px-6 py-2 text-[11px] font-bold uppercase tracking-caps ${
              tab === t
                ? 'bg-ink text-cream'
                : 'bg-paper text-ink hover:bg-cream'
            } ${t === 'videos' ? 'border-r-2 border-ink' : ''}`}
          >
            {t}
          </button>
        ))}
      </div>
      {tab === 'videos' ? <VideosTab /> : <JobsTab />}
    </div>
  );
}
