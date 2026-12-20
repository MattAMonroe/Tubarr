import { useEffect, useState } from 'react';
import { api } from '../api.js';
import { Button, ErrorNote, Modal } from './ui.jsx';

// ErrorLogModal shows the full stored yt-dlp log for a video whose
// download failed. The list views only carry a truncated summary; the
// complete output is fetched on open.
export default function ErrorLogModal({ video, onClose }) {
  const [data, setData] = useState(null);
  const [error, setError] = useState('');

  useEffect(() => {
    let live = true;
    api
      .videoLog(video.id)
      .then((d) => live && setData(d))
      .catch((e) => live && setError(e.message));
    return () => {
      live = false;
    };
  }, [video.id]);

  const log = data?.error_log || '';

  return (
    <Modal title={video.title} onClose={onClose} wide>
      <ErrorNote>{error}</ErrorNote>
      {data?.error && (
        <p className="mb-3 break-words text-xs font-bold text-red">
          {data.error}
        </p>
      )}
      {log ? (
        <pre className="max-h-96 overflow-auto border-2 border-ink bg-cream p-3 text-xs leading-relaxed whitespace-pre-wrap">
          {log}
        </pre>
      ) : (
        !error &&
        data && (
          <p className="text-sm text-smoke">
            No full log stored for this video: it failed before log capture
            was added, or it is not in a failed state. Retry it to record a
            fresh log.
          </p>
        )
      )}
      <div className="mt-4 flex justify-end">
        <Button variant="ghost" onClick={onClose}>
          Close
        </Button>
      </div>
    </Modal>
  );
}