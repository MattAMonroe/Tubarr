import { useEffect, useState } from 'react';
import { Link } from 'react-router-dom';
import { api, formatBytes, formatTime } from '../api.js';
import { Card, ProgressBar, SectionHead, StatusBadge } from '../components/ui.jsx';

const REFRESH_MS = 5000;

function StatTile({ label, value, span = '', accent = false, to }) {
  const body = (
    <Card accent={accent} className={span}>
      <p className="label-caps">{label}</p>
      <p className="mt-2 text-5xl font-extrabold tracking-tightest">{value}</p>
    </Card>
  );
  if (!to) return body;
  return (
    <Link to={to} className="block transition-transform hover:-translate-y-0.5">
      {body}
    </Link>
  );
}

export default function Dashboard() {
  const [stats, setStats] = useState(null);
  const [error, setError] = useState('');

  useEffect(() => {
    let alive = true;
    const load = () =>
      api
        .stats()
        .then((s) => alive && (setStats(s), setError('')))
        .catch((e) => alive && setError(e.message));
    load();
    const t = setInterval(load, REFRESH_MS);
    return () => {
      alive = false;
      clearInterval(t);
    };
  }, []);

  if (error && !stats) {
    return <p className="text-red">{error}</p>;
  }
  if (!stats) {
    return <p className="label-caps">Loading…</p>;
  }

  return (
    <div>
      <SectionHead index="01" kicker="Overview" title="Dashboard" />

      <div className="grid auto-rows-[minmax(120px,auto)] grid-cols-1 gap-5 md:grid-cols-4">
        <StatTile label="Channels" value={stats.channels} to="/channels" />
        <StatTile label="Playlists" value={stats.playlists} to="/channels" />
        <StatTile label="Videos" value={stats.videos} to="/history" />
        <StatTile label="Storage" value={formatBytes(stats.storage_bytes)} />

        <StatTile label="Done" value={stats.done} to="/history" />
        <StatTile label="Queued" value={stats.queued} to="/queue" />
        <StatTile label="Downloading" value={stats.downloading} to="/queue" />
        <StatTile
          label="Failed"
          value={stats.failed}
          accent={stats.failed > 0}
          to="/history"
        />

        <Card className="md:col-span-2 md:row-span-2" accent>
          <p className="label-caps mb-3">Recent jobs</p>
          <ul className="divide-y divide-ink/15">
            {(stats.recent_jobs || []).map((job) => (
              <li key={job.id} className="flex items-center justify-between py-2">
                <div>
                  <p className="text-sm font-bold uppercase tracking-wide">
                    {job.kind.replaceAll('_', ' ')}
                  </p>
                  <p className="text-xs text-smoke">{formatTime(job.started_at)}</p>
                </div>
                <StatusBadge status={job.status} />
              </li>
            ))}
            {(stats.recent_jobs || []).length === 0 && (
              <li className="py-2 text-sm text-smoke">No jobs yet.</li>
            )}
          </ul>
        </Card>

        <Card className="md:col-span-2">
          <p className="label-caps mb-3">Recent videos</p>
          <ul className="divide-y divide-ink/15">
            {(stats.recent_videos || []).map((v) => (
              <li key={v.id} className="py-2">
                <div className="flex items-center justify-between gap-2">
                  <p className="truncate text-sm font-bold">{v.title}</p>
                  <StatusBadge status={v.status} />
                </div>
                {v.status === 'downloading' && (
                  <div className="mt-1">
                    <ProgressBar value={v.progress} />
                  </div>
                )}
                <p className="text-xs text-smoke">{v.channel_name}</p>
              </li>
            ))}
            {(stats.recent_videos || []).length === 0 && (
              <li className="py-2 text-sm text-smoke">Nothing tracked yet.</li>
            )}
          </ul>
        </Card>
      </div>
    </div>
  );
}
