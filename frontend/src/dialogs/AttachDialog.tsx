import { useEffect, useState } from "react";
import type {
  LocalFile,
  Title,
} from "../../bindings/doramaw/internal/models/models.js";
import { Catalog, Library, errorText, imageUrl } from "../api";
import { Empty, ErrorBox, Icon, Modal, Spinner, useToast } from "../components";
import { useDebounced } from "../hooks";

export default function AttachDialog({
  file,
  onClose,
  onDone,
}: {
  file: LocalFile;
  onClose: () => void;
  onDone: () => void;
}) {
  const toast = useToast();
  const [query, setQuery] = useState(file.titleName || "");
  const debounced = useDebounced(query.trim(), 350);
  const [results, setResults] = useState<Title[]>([]);
  const [loading, setLoading] = useState(false);
  const [chosen, setChosen] = useState<Title | null>(null);
  const [season, setSeason] = useState(file.season || 1);
  const [episode, setEpisode] = useState(file.episode || 1);
  const [error, setError] = useState<string | undefined>();

  useEffect(() => {
    if (debounced.length < 2) {
      setResults([]);
      return;
    }
    let alive = true;
    setLoading(true);
    setError(undefined);
    Catalog.Search(debounced, 1)
      .then((page) => alive && setResults(page.items ?? []))
      .catch((err) => alive && setError(errorText(err)))
      .finally(() => alive && setLoading(false));
    return () => {
      alive = false;
    };
  }, [debounced]);

  const attach = async () => {
    if (!chosen) return;
    try {
      await Library.AttachFile(file.id, chosen.id, season, episode);
      toast("Файл привязан", "ok");
      onDone();
      onClose();
    } catch (err) {
      setError(errorText(err));
    }
  };

  return (
    <Modal
      title="Привязать файл к тайтлу"
      onClose={onClose}
      footer={
        <>
          <button className="btn ghost" onClick={onClose}>
            Отмена
          </button>
          <button className="btn primary" disabled={!chosen} onClick={attach}>
            <Icon name="check" size={15} /> Привязать
          </button>
        </>
      }
    >
      <div className="subtle" style={{ marginBottom: 12 }}>
        {file.path}
      </div>
      <div className="field" style={{ marginBottom: 12 }}>
        <span>Поиск тайтла</span>
        <input
          className="input"
          value={query}
          onChange={(e) => {
            setQuery(e.target.value);
            setChosen(null);
          }}
          placeholder="Название"
        />
      </div>

      {error ? <ErrorBox text={error} /> : null}
      {loading ? (
        <div className="center-loader">
          <Spinner />
        </div>
      ) : null}

      {!loading && debounced.length >= 2 && results.length === 0 ? (
        <Empty title="Ничего не найдено" />
      ) : null}

      <div style={{ maxHeight: 300, overflowY: "auto", marginBottom: 12 }}>
        {results.map((t) => (
          <button
            key={t.id}
            className="list-row"
            style={{
              width: "100%",
              background:
                chosen?.id === t.id ? "var(--panel-2)" : "transparent",
              border: 0,
              color: "inherit",
            }}
            onClick={() => setChosen(t)}
          >
            <div className="list-thumb">
              {t.posterPath ? (
                <img src={imageUrl(t.posterPath, "w185")} alt="" />
              ) : null}
            </div>
            <div>
              <div className="list-title">{t.name}</div>
              <div className="list-sub">
                {[t.firstAirDate?.slice(0, 4), t.originalName]
                  .filter(Boolean)
                  .join(" · ")}
              </div>
            </div>
            {chosen?.id === t.id ? <Icon name="check" size={16} /> : null}
          </button>
        ))}
      </div>

      <div className="inline">
        <div className="field" style={{ width: 120 }}>
          <span>Сезон</span>
          <input
            className="input"
            type="number"
            min={0}
            value={season}
            onChange={(e) => setSeason(Number(e.target.value))}
          />
        </div>
        <div className="field" style={{ width: 120 }}>
          <span>Серия</span>
          <input
            className="input"
            type="number"
            min={0}
            value={episode}
            onChange={(e) => setEpisode(Number(e.target.value))}
          />
        </div>
      </div>
    </Modal>
  );
}
