import { useCallback, useEffect, useState } from 'react';
import { Link } from 'react-router-dom';
import { api } from '../api.js';
import {
  Button,
  Card,
  Checkbox,
  ErrorNote,
  Field,
  Input,
  Modal,
  SectionHead,
  Select,
} from '../components/ui.jsx';

const HEIGHTS = [
  { value: 0, label: 'Any (best)' },
  { value: 2160, label: '2160p' },
  { value: 1440, label: '1440p' },
  { value: 1080, label: '1080p' },
  { value: 720, label: '720p' },
  { value: 480, label: '480p' },
];

export function todayStr() {
  return new Date().toISOString().slice(0, 10);
}

const emptyItem = {
  name: '',
  url: '',
  interval_hours: 6,
  max_height: 0,
  format: '',
  subtitles: false,
  date_after: todayStr(),
  playlists_only: false,
};

function ItemForm({
  value,
  onChange,
  submitLabel,
  onSubmit,
  busy,
  showDate,
  showPlaylistsOnly,
}) {
  const set = (patch) => onChange({ ...value, ...patch });
  return (
    <form
      onSubmit={(e) => {
        e.preventDefault();
        onSubmit();
      }}
      className="space-y-3"
    >
      <Field label="Name">
        <Input
          value={value.name}
          onChange={(e) => set({ name: e.target.value })}
          required
        />
      </Field>
      <Field label="URL">
        <Input
          value={value.url}
          onChange={(e) => set({ url: e.target.value })}
          placeholder="https://www.youtube.com/…"
          required
        />
      </Field>
      <div className="grid grid-cols-2 gap-3">
        <Field label="Check every (hours)">
          <Input
            type="number"
            min="1"
            value={value.interval_hours}
            onChange={(e) => set({ interval_hours: Number(e.target.value) })}
          />
        </Field>
        <Field label="Max resolution">
          <Select
            value={value.max_height}
            onChange={(e) => set({ max_height: Number(e.target.value) })}
          >
            {HEIGHTS.map((h) => (
              <option key={h.value} value={h.value}>
                {h.label}
              </option>
            ))}
          </Select>
        </Field>
      </div>
      <Field label="Format selector" hint="Optional. Overrides the resolution pick.">
        <Input
          value={value.format}
          onChange={(e) => set({ format: e.target.value })}
          placeholder="bestvideo*+bestaudio/best"
        />
      </Field>
      {showDate && (
        <Field
          label="Download from date"
          hint="Only queue videos published on or after this date. Empty means no limit."
        >
          <Input
            type="date"
            value={value.date_after}
            onChange={(e) => set({ date_after: e.target.value })}
          />
        </Field>
      )}
      <Checkbox
        label="Download subtitles"
        checked={value.subtitles}
        onChange={(e) => set({ subtitles: e.target.checked })}
      />
      {showPlaylistsOnly && (
        <Checkbox
          label="Playlists only"
          hint="Skip the channel's uploads; download only its registered playlists."
          checked={value.playlists_only}
          onChange={(e) => set({ playlists_only: e.target.checked })}
        />
      )}
      <Button type="submit" disabled={busy} className="w-full">
        {submitLabel}
      </Button>
    </form>
  );
}

function toForm(channel) {
  return {
    name: channel.name,
    url: channel.url,
    interval_hours: Math.round(channel.check_interval_seconds / 3600) || 1,
    max_height: channel.max_height,
    format: channel.format,
    subtitles: channel.subtitles,
    date_after: channel.date_after || '',
    playlists_only: channel.playlists_only,
  };
}

function fromForm(form) {
  return {
    name: form.name,
    url: form.url,
    check_interval_seconds: Math.max(1, form.interval_hours) * 3600,
    max_height: form.max_height,
    format: form.format,
    subtitles: form.subtitles,
    date_after: form.date_after || '',
    playlists_only: !!form.playlists_only,
  };
}

function PlaylistRow({ playlist, onChanged, onError }) {
  const [busy, setBusy] = useState(false);

  const act = async (fn) => {
    setBusy(true);
    try {
      await fn();
      onChanged();
    } catch (e) {
      onError(e.message);
    } finally {
      setBusy(false);
    }
  };

  return (
    <li className="flex items-center justify-between gap-3 py-2">
      <div className="min-w-0">
        <p className="truncate text-sm font-bold">{playlist.name}</p>
        <p className="truncate text-xs text-smoke">{playlist.url}</p>
      </div>
      <div className="flex shrink-0 items-center gap-2">
        <span className="label-caps">
          {playlist.video_count} videos / {playlist.done_count} done
        </span>
        <Button
          variant="ghost"
          disabled={busy}
          onClick={() => act(() => api.downloadPlaylist(playlist.id))}
        >
          Download
        </Button>
        <Button
          variant="danger"
          disabled={busy}
          onClick={() => {
            if (confirm(`Delete playlist "${playlist.name}"?`)) {
              act(() => api.deletePlaylist(playlist.id));
            }
          }}
        >
          ✕
        </Button>
      </div>
    </li>
  );
}

function ChannelCard({ channel, playlists, onChanged, onError }) {
  const [editing, setEditing] = useState(false);
  const [form, setForm] = useState(() => toForm(channel));
  const [addingPlaylist, setAddingPlaylist] = useState(false);
  const [playlistForm, setPlaylistForm] = useState(emptyItem);
  const [busy, setBusy] = useState(false);

  useEffect(() => setForm(toForm(channel)), [channel]);

  const act = async (fn) => {
    setBusy(true);
    try {
      await fn();
      onChanged();
    } catch (e) {
      onError(e.message);
    } finally {
      setBusy(false);
    }
  };

  const save = () =>
    act(() => api.updateChannel(channel.id, fromForm(form))).then(() =>
      setEditing(false),
    );

  const addPlaylist = () =>
    act(async () => {
      await api.createPlaylist(channel.id, fromForm(playlistForm));
      setPlaylistForm(emptyItem);
      setAddingPlaylist(false);
    });

  return (
    <Card className="mb-6">
      <div className="flex flex-wrap items-start justify-between gap-4">
        <div className="min-w-0">
          <Link
            to={`/channels/${channel.id}`}
            className="text-2xl font-extrabold uppercase tracking-tight hover:text-red"
          >
            {channel.name}
          </Link>
          <p className="truncate text-xs text-smoke">{channel.url}</p>
          <p className="label-caps mt-1">
            {channel.playlist_count} playlists · {channel.video_count} videos ·{' '}
            {channel.done_count} done · checks every{' '}
            {Math.round(channel.check_interval_seconds / 3600)}h · from{' '}
            {channel.date_after || 'beginning'}
            {channel.playlists_only && ' · playlists only'}
          </p>
        </div>
        <div className="flex flex-wrap items-center gap-2">
          <Button
            disabled={busy || channel.playlists_only}
            onClick={() => act(() => api.downloadChannel(channel.id))}
            title={
              channel.playlists_only
                ? 'Playlists-only: use each playlist’s Download button'
                : "Queue videos from the channel's download-from date"
            }
          >
            Download all
          </Button>
          <Button variant="ghost" disabled={busy} onClick={() => setEditing(true)}>
            Edit
          </Button>
          <Button
            variant="danger"
            disabled={busy}
            onClick={() => {
              if (confirm(`Delete channel "${channel.name}" and its entries?`)) {
                act(() => api.deleteChannel(channel.id));
              }
            }}
          >
            Delete
          </Button>
        </div>
      </div>

      <div className="mt-4 border-t-2 border-ink/15 pt-3">
        <div className="mb-2 flex items-center justify-between">
          <p className="label-caps">Playlists</p>
          <button
            onClick={() => setAddingPlaylist(!addingPlaylist)}
            className="text-[11px] font-bold uppercase tracking-caps text-red hover:underline"
          >
            {addingPlaylist ? 'Cancel' : '+ Add playlist'}
          </button>
        </div>
        {addingPlaylist && (
          <div className="mb-4 max-w-md border-2 border-ink bg-cream p-4">
            <ItemForm
              value={playlistForm}
              onChange={setPlaylistForm}
              submitLabel="Add playlist"
              onSubmit={addPlaylist}
              busy={busy}
            />
          </div>
        )}
        <ul className="divide-y divide-ink/15">
          {playlists.map((pl) => (
            <PlaylistRow
              key={pl.id}
              playlist={pl}
              onChanged={onChanged}
              onError={onError}
            />
          ))}
          {playlists.length === 0 && !addingPlaylist && (
            <li className="py-2 text-sm text-smoke">
              {channel.playlists_only
                ? 'No playlists. This channel is playlists-only, so nothing will download until you add one.'
                : 'No playlists. Videos outside playlists land in Uploads.'}
            </li>
          )}
        </ul>
      </div>

      {editing && (
        <Modal title="Edit channel" onClose={() => setEditing(false)}>
          <ItemForm
            value={form}
            onChange={setForm}
            submitLabel="Save changes"
            onSubmit={save}
            busy={busy}
            showDate
            showPlaylistsOnly
          />
        </Modal>
      )}
    </Card>
  );
}

export default function Channels() {
  const [channels, setChannels] = useState([]);
  const [playlistsByChannel, setPlaylistsByChannel] = useState({});
  const [error, setError] = useState('');
  const [adding, setAdding] = useState(false);
  const [form, setForm] = useState(emptyItem);
  const [busy, setBusy] = useState(false);

  const load = useCallback(() => {
    api
      .channels()
      .then(async (chs) => {
        setChannels(chs);
        const entries = await Promise.all(
          chs.map((ch) =>
            api.playlists(ch.id).then((pls) => [ch.id, pls]).catch(() => [ch.id, []]),
          ),
        );
        setPlaylistsByChannel(Object.fromEntries(entries));
        setError('');
      })
      .catch((e) => setError(e.message));
  }, []);

  useEffect(load, [load]);

  const createChannel = async () => {
    setBusy(true);
    try {
      await api.createChannel(fromForm(form));
      setAdding(false);
      setForm(emptyItem);
      load();
    } catch (e) {
      setError(e.message);
    } finally {
      setBusy(false);
    }
  };

  return (
    <div>
      <SectionHead
        index="02"
        kicker="Library"
        title="Channels"
        action={
          <Button onClick={() => setAdding(true)}>+ Add channel</Button>
        }
      />

      <ErrorNote>{error}</ErrorNote>

      {channels.length === 0 && !adding && (
        <Card className="mb-6">
          <p className="text-sm text-smoke">
            No channels registered. Add one to start tracking videos.
          </p>
        </Card>
      )}

      {channels.map((ch) => (
        <ChannelCard
          key={ch.id}
          channel={ch}
          playlists={playlistsByChannel[ch.id] || []}
          onChanged={load}
          onError={setError}
        />
      ))}

      {adding && (
        <Modal title="Add channel" onClose={() => setAdding(false)}>
          <ItemForm
            value={form}
            onChange={setForm}
            submitLabel="Add channel"
            onSubmit={createChannel}
            busy={busy}
            showDate
            showPlaylistsOnly
          />
        </Modal>
      )}
    </div>
  );
}
