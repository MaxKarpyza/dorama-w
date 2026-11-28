import { useEffect, useState } from "react";
import type { Source } from "../../bindings/doramaw/internal/models/models.js";
import { Library, errorText } from "../api";
import { ErrorBox, Icon, Modal, useToast } from "../components";

export default function SourceDialog({
  titleId,
  season,
  episode,
  onClose,
}: {
  titleId: string;
  season: number;
  episode: number;
  onClose: () => void;
}) {
  const toast = useToast();
  const [sources, setSources] = useState<Source[]>([]);
  const [label, setLabel] = useState("");
  const [url, setUrl] = useState("");
  const [kind, setKind] = useState("voice");
  const [error, setError] = useState<string | undefined>();

  const load = () => {
    Library.Sources(titleId, season, episode)
      .then((list) => setSources(list ?? []))
      .catch((err) => setError(errorText(err)));
  };

  useEffect(load, [titleId, season, episode]);

  const save = async () => {
    if (!url.trim()) {
      setError("Укажите ссылку");
      return;
    }
    try {
      await Library.SaveSource({
        titleId,
        season,
        episode,
        kind,
        label: label.trim() || (kind === "subs" ? "Субтитры" : "Озвучка"),
        url: url.trim(),
        priority: 0,
      });
      setLabel("");
      setUrl("");
      setError(undefined);
      toast("Источник сохранён", "ok");
      load();
    } catch (err) {
      setError(errorText(err));
    }
  };

  return (
    <Modal
      title={`Источники · S${String(season).padStart(2, "0")}E${String(episode).padStart(2, "0")}`}
      onClose={onClose}
      footer={
        <button className="btn" onClick={onClose}>
          Готово
        </button>
      }
    >
      {sources.length === 0 ? (
        <div className="subtle" style={{ marginBottom: 14 }}>
          Пока нет сохранённых источников.
        </div>
      ) : (
        <div className="rows" style={{ marginBottom: 16 }}>
          {sources.map((s) => (
            <div key={s.id} className="kv" style={{ alignItems: "center" }}>
              <span>
                {s.kind === "subs" ? "Субтитры" : "Озвучка"} · {s.label}
                <div
                  className="subtle"
                  style={{
                    maxWidth: 380,
                    overflow: "hidden",
                    textOverflow: "ellipsis",
                    whiteSpace: "nowrap",
                  }}
                >
                  {s.url}
                </div>
              </span>
              <button
                className="btn icon ghost small"
                onClick={async () => {
                  try {
                    await Library.DeleteSource(s.id);
                    load();
                  } catch (err) {
                    setError(errorText(err));
                  }
                }}
                aria-label="Удалить"
              >
                <Icon name="trash" size={14} />
              </button>
            </div>
          ))}
        </div>
      )}

      <div className="panel-title" style={{ fontSize: 16 }}>
        Добавить
      </div>
      <div className="inline" style={{ marginBottom: 10 }}>
        <div className="field" style={{ width: 160 }}>
          <span>Тип</span>
          <select
            className="select"
            value={kind}
            onChange={(e) => setKind(e.target.value)}
          >
            <option value="voice">Озвучка</option>
            <option value="subs">Субтитры</option>
          </select>
        </div>
        <div className="field" style={{ flex: 1, minWidth: 200 }}>
          <span>Подпись</span>
          <input
            className="input"
            placeholder="Например, «Дубляж A»"
            value={label}
            onChange={(e) => setLabel(e.target.value)}
          />
        </div>
      </div>
      <div className="field" style={{ marginBottom: 10 }}>
        <span>Ссылка</span>
        <input
          className="input"
          placeholder="https://…/master.m3u8"
          value={url}
          onChange={(e) => setUrl(e.target.value)}
        />
      </div>
      {error ? <ErrorBox text={error} /> : null}
      <button className="btn primary" onClick={save} style={{ marginTop: 6 }}>
        <Icon name="plus" size={15} /> Сохранить источник
      </button>
    </Modal>
  );
}
