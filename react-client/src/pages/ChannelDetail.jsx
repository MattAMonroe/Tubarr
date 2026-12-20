import { useCallback, useEffect, useState } from 'react';
import { Link, useParams } from 'react-router-dom';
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
} from '../components/ui.jsx';

const REFRESH_MS = 5000;
const STATUSES = ['', 'queued', 'downloading', 'done', 'failed'];

// ChannelDetail shows one channel's settings, playlists, and every
// tracked video for it.
export default function ChannelDetail() {
  const { id } = useParams();
  const [channel, setChannel] = useState(null);
  const [playlists, setPlaylists] = useState([]);
  const [videos, setVideos] = useState({ items: [], total: 0 });
  const [status, setStatus] = useState('');
  const [error, setError] = useState('');
  const [busy, setBusy] = useState(false);
  const [logVideo, setLogVideo] = useState(null);

  const loadChannel = useCallback(() => {
    api
      .channel(id)
      .then((ch) => {
        setChannel(ch);
        return api.playlists(id).catch(() => []);
      })
      .then((pls) => setPlaylists(pls || []))
      .catch((e) => setError(e.message));
  }, [id]);

  const loadVideos = useCallback(() => {
    const params = { channel_id: id, limit: '200' };
    if (status) params.status = status;
    api
      .videos(params)
      .then((d) => {
        setVideos(d);
        setError('');
      })
      .catch((e) => setError(e.message));
  }, [id, status]);

  useEffect(loadChannel, [loadChannel]);
  useEffect(() => {
    loadVideos();
    const t = setInterval(loadVideos, REFRESH_MS);
    return () => clearInterval(t);
  }, [loadVideos]);

  const act = async (fn) => {
    setBusy(true);
    try {
      await fn();
      setError('');
    } catch (e) {
      setError(e.message);
    } finally {
      setBusy(false);
    }
  };

  if (!channel) {
    return (
      <div>
        <ErrorNote>{error}</ErrorNote>
        <p className="label-caps">Loading…</p>
      </div>
    );
  }

  return (
    <div>
      <SectionHead
        index="02"
        kicker="Library"
        title={channel.name}
        action={
          <Button
            disabled={busy}
            onClick={() => act(() => api.downloadChannel(id))}
            title="Queue videos from the channel's download-from date"
          >
            Download all
          </Button>
        }
      />

      <p className="mb-6">
        <Link to="/channels" className="text-xs font-bold text-red hover:underline">
          ← All channels
        </Link>
      </p>

      <div className="mb-6 grid grid-cols-2 gap-5 md:grid-cols-4">
        <Card>
          <p className="label-caps">Download from</p>
          <p className="mt-2 text-xl font-extrabold">
            {channel.date_after || 'Beginning'}
          </p>
        </Card>
        <Card>
          <p className="label-caps">Checks every</p>
          <p className="mt-2 text-xl font-extrabold">
            {Math.round(channel.check_interval_seconds / 3600)}h
          </p>
          <p className="text-xs text-smoke">Last: {formatTime(channel.last_checked_at)}</p>
        </Card>
        <Card>
          <p className="label-caps">Videos</p>
          <p className="mt-2 text-xl font-extrabold">{channel.video_count}</p>
        </Card>
        <Card accent>
          <p className="label-caps">Downloaded</p>
          <p className="mt-2 text-xl font-extrabold">{channel.done_count}</p>
        </Card>
      </div>

      <p className="mb-2 truncate text-xs text-smoke">{channel.url}</p>

      <div className="mb-6">
        <p className="label-caps mb-2">Playlists ({playlists.length})</p>
        <ul className="divide-y divide-ink/15 border-2 border-ink bg-paper px-4 shadow-brut">
          {playlists.map((pl) => (
            <li key={pl.id} className="flex items-center justify-between py-2">
              <span className="truncate text-sm font-bold">{pl.name}</span>
              <span className="label-caps shrink-0">
                {pl.video_count} videos / {pl.done_count} done
              </span>
            </li>
          ))}
          {playlists.length === 0 && (
            <li className="py-2 text-sm text-smoke">
              No playlists. Videos outside playlists land in Uploads.
            </li>
          )}
        </ul>
      </div>

      <div className="mb-4 flex flex-wrap items-center gap-3">
        <Select value={status} onChange={(e) => setStatus(e.target.value)}>
          {STATUSES.map((s) => (
            <option key={s} value={s}>
              {s === '' ? 'All statuses' : s}
            </option>
          ))}
        </Select>
        <span className="label-caps">{videos.total} videos</span>
      </div>

      <Card className="overflow-x-auto !p-0">
        <table className="w-full text-left text-sm">
          <thead>
            <tr className="border-b-2 border-ink">
              {['#', 'Title', 'Playlist', 'Status', 'Downloaded', ''].map((h) => (
                <th key={h} className="label-caps px-4 py-3">
                  {h}
                </th>
              ))}
            </tr>
          </thead>
          <tbody className="divide-y divide-ink/15">
            {videos.items.map((v) => (
              <tr key={v.id} className="align-top">
                <td className="px-4 py-3 font-bold">{v.position}</td>
                <td className="max-w-md px-4 py-3">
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
                        disabled={busy}
                        onClick={() => act(() => api.retryVideo(v.id))}
                      >
                        Retry
                      </Button>
                    )}
                    {v.status !== 'downloading' && (
                      <Button
                        variant="danger"
                        disabled={busy}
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
            {videos.items.length === 0 && (
              <tr>
                <td colSpan={6} className="px-4 py-6 text-sm text-smoke">
                  No videos tracked for this channel yet.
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