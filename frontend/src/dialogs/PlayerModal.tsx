import { useEffect, useRef, useState } from "react";
import type { LocalFile } from "../../bindings/doramaw/internal/models/models.js";
import { Library, Player, errorText } from "../api";
import { ErrorBox, Icon, Modal, Spinner, useToast } from "../components";
import { playExternal } from "../platform";

export default function PlayerModal({
  file,
  onClose,
}: {
  file: LocalFile;
  onClose: () => void;
}) {
  const toast = useToast();
  const [url, setUrl] = useState("");
  const [error, setError] = useState<string | undefined>();
  const videoRef = useRef<HTMLVideoElement | null>(null);
  const lastSaved = useRef(0);

  useEffect(() => {
    Player.MediaURL(file.id)
      .then(setUrl)
      .catch((err) => setError(errorText(err)));
  }, [file.id]);

  const savePosition = (force = false) => {
    const video = videoRef.current;
    if (!video || !file.titleId) return;
    const now = Date.now();
    if (!force && now - lastSaved.current < 5000) return;
    lastSaved.current = now;
    Library.SetPosition(
      file.titleId,
      file.season,
      file.episode,
      Math.round(video.currentTime * 1000),
      Math.round((video.duration || 0) * 1000),
    ).catch(() => {});
  };

  const close = () => {
    savePosition(true);
    onClose();
  };

  return (
    <Modal
      title={file.titleName || "Просмотр"}
      onClose={close}
      wide
      footer={
        <>
          <button
            className="btn ghost"
            onClick={async () => {
              try {
                await playExternal(file.id, file.path);
              } catch (err) {
                toast(errorText(err), "error");
              }
            }}
          >
            <Icon name="external" size={15} /> Внешний плеер
          </button>
          <button className="btn" onClick={close}>
            Закрыть
          </button>
        </>
      }
    >
      <div className="player-box">
        {error ? <ErrorBox text={error} /> : null}
        {!url && !error ? (
          <div className="center-loader">
            <Spinner big />
          </div>
        ) : null}
        {url ? (
          <video
            ref={videoRef}
            src={url}
            controls
            autoPlay
            playsInline
            onTimeUpdate={() => savePosition()}
            onPause={() => savePosition(true)}
          />
        ) : null}
        <div className="subtle" style={{ marginTop: 10 }}>
          {file.season > 0
            ? `Сезон ${file.season}, серия ${file.episode} · `
            : ""}
          {file.vcodec ? `${file.vcodec.toUpperCase()} · ` : ""}
          {file.width > 0 ? `${file.width}×${file.height}` : ""}
        </div>
      </div>
    </Modal>
  );
}
