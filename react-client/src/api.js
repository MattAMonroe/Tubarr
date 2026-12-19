const BASE = '/api';

async function request(path, { method = 'GET', body } = {}) {
  const res = await fetch(BASE + path, {
    method,
    headers: body !== undefined ? { 'Content-Type': 'application/json' } : undefined,
    body: body !== undefined ? JSON.stringify(body) : undefined,
    credentials: 'same-origin',
  });
  if (res.status === 204) return null;
  const data = await res.json().catch(() => null);
  if (!res.ok) {
    throw new Error((data && data.error) || `Request failed (${res.status})`);
  }
  return data;
}

export const api = {
  policy: () => request('/auth/policy'),
  register: (username, password) =>
    request('/auth/register', { method: 'POST', body: { username, password } }),
  login: (username, password) =>
    request('/auth/login', { method: 'POST', body: { username, password } }),
  logout: () => request('/auth/logout', { method: 'POST' }),
  me: () => request('/auth/me'),

  stats: () => request('/stats'),

  channels: () => request('/channels'),
  createChannel: (data) => request('/channels', { method: 'POST', body: data }),
  updateChannel: (id, data) =>
    request(`/channels/${id}`, { method: 'PUT', body: data }),
  deleteChannel: (id) => request(`/channels/${id}`, { method: 'DELETE' }),
  downloadChannel: (id, dateAfter) =>
    request(`/channels/${id}/download`, {
      method: 'POST',
      body: { date_after: dateAfter || '' },
    }),

  playlists: (channelId) => request(`/channels/${channelId}/playlists`),
  createPlaylist: (channelId, data) =>
    request(`/channels/${channelId}/playlists`, { method: 'POST', body: data }),
  updatePlaylist: (id, data) =>
    request(`/playlists/${id}`, { method: 'PUT', body: data }),
  deletePlaylist: (id) => request(`/playlists/${id}`, { method: 'DELETE' }),
  downloadPlaylist: (id) =>
    request(`/playlists/${id}/download`, { method: 'POST', body: {} }),

  videos: (params = {}) =>
    request('/videos?' + new URLSearchParams(params)),
  deleteVideo: (id) => request(`/videos/${id}`, { method: 'DELETE' }),
  retryVideo: (id) => request(`/videos/${id}/retry`, { method: 'POST' }),

  jobs: (limit = 50) => request(`/jobs?limit=${limit}`),
  job: (id) => request(`/jobs/${id}`),
};

export function formatBytes(n) {
  if (!n) return '0 B';
  const units = ['B', 'KB', 'MB', 'GB', 'TB'];
  const i = Math.min(Math.floor(Math.log(n) / Math.log(1024)), units.length - 1);
  return `${(n / Math.pow(1024, i)).toFixed(i === 0 ? 0 : 1)} ${units[i]}`;
}

export function formatTime(iso) {
  if (!iso) return '—';
  return new Date(iso).toLocaleString();
}
