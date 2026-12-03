import { useEffect, useState } from "react";
import type { FolderListing } from "../../bindings/doramaw/internal/models/models.js";
import { Settings as SettingsApi } from "../api";
import { ErrorBox, Icon, Modal, Spinner } from "../components";
import {
  closeFolderPicker,
  folderPickerRequest,
  onFolderPicker,
} from "../platform";

const NO_ACCESS =
  "Нет доступа к папке. Выдайте «Доступ ко всем файлам» в настройках";

/**
 * Браузер папок для Android: системного диалога выбора каталога там нет.
 * Открывается глобально из App, чтобы вызывать pickFolder из любой страницы.
 */
export default function FolderPicker() {
  const [open, setOpen] = useState(false);
  const [title, setTitle] = useState("");
  const [path, setPath] = useState("");
  const [listing, setListing] = useState<FolderListing | null>(null);
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState<string | undefined>();

  useEffect(
    () =>
      onFolderPicker(() => {
        const request = folderPickerRequest();
        setOpen(!!request);
        setTitle(request?.title ?? "");
        if (request) {
          setPath("");
          setListing(null);
          setError(undefined);
        }
      }),
    [],
  );

  useEffect(() => {
    if (!open) return;
    let alive = true;
    setLoading(true);
    setError(undefined);
    setListing(null);
    SettingsApi.ListFolders(path)
      .then((result) => {
        if (!alive) return;
        // Единственный корень (Android) — сразу показываем его содержимое.
        const roots = result.dirs ?? [];
        if (!path && !result.parent && roots.length === 1) {
          setPath(roots[0].path);
          return;
        }
        setListing(result);
        setLoading(false);
      })
      .catch(() => {
        if (!alive) return;
        setListing(null);
        setError(NO_ACCESS);
        setLoading(false);
      });
    return () => {
      alive = false;
    };
  }, [open, path]);

  if (!open) return null;

  const dirs = listing?.dirs ?? [];
  const canGoUp = !!listing?.parent;
  const canSelect = path !== "";

  const cancel = () => closeFolderPicker("");
  const choose = () => closeFolderPicker(path);

  return (
    <Modal
      title={path || "Память устройства"}
      onClose={cancel}
      className="picker"
      footer={
        <>
          <button className="btn ghost" onClick={cancel}>
            Отмена
          </button>
          <button
            className="btn primary"
            disabled={!canSelect}
            onClick={choose}
          >
            <Icon name="check" size={15} /> Выбрать эту папку
          </button>
        </>
      }
    >
      <div className="picker-body">
        <div className="subtle" style={{ marginBottom: 10 }}>
          {title}
        </div>

        <div className="inline" style={{ marginBottom: 10 }}>
          <button
            className="btn small ghost"
            disabled={!canGoUp}
            onClick={() => setPath(listing?.parent ?? "")}
          >
            <Icon name="arrowUp" size={14} /> Вверх
          </button>
        </div>

        {error ? <ErrorBox text={error} /> : null}
        {loading ? (
          <div className="center-loader">
            <Spinner />
          </div>
        ) : null}

        {!loading && !error && dirs.length === 0 ? (
          <div className="subtle">Внутри нет папок</div>
        ) : null}

        {dirs.map((dir) => (
          <button
            key={dir.path}
            className="list-row"
            style={{
              width: "100%",
              background: "transparent",
              border: 0,
              color: "inherit",
              textAlign: "left",
            }}
            onClick={() => setPath(dir.path)}
          >
            <span
              style={{
                display: "grid",
                placeItems: "center",
                height: "100%",
              }}
            >
              <Icon name="folder" size={18} />
            </span>
            <div className="list-title">{dir.name}</div>
            <Icon name="chevronRight" size={14} />
          </button>
        ))}
      </div>
    </Modal>
  );
}
