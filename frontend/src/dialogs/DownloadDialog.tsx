import { useEffect, useMemo, useState } from "react";
import type {
  ProbeResult,
  Source,
  Variant,
} from "../../bindings/doramaw/internal/models/models.js";
import { Downloads, Library, errorText } from "../api";
import { useApp } from "../context";
import { Icon, Modal, useToast } from "../components";

export default function DownloadDialog({
  titleId,
  titleName,
  season,
  episode,
  onClose,
}: {
  titleId: string;
  titleName: string;
  season: number;
  episode: number;
  onClose: () => void;
}) {
  const toast = useToast();
  const { settings } = useApp();
  const [url, setUrl] = useState("");
  const [label, setLabel] = useState(
    season > 0 && episode > 0
      ? `${titleName} S${String(season).padStart(2, "0")}E${String(episode).padStart(2, "0")}`
      : titleName,
  );
  const [sources, setSources] = useState<Source[]>([]);
  const [probe, setProbe] = useState<ProbeResult | null>(null);
  const [variantId, setVariantId] = useState("");
  const [probing, setProbing] = useState(false);
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState<string | undefined>();

  useEffect(() => {
    Library.Sources(titleId, season, episode)
      .then((list) => setSources(list ?? []))
      .catch(() => {});
  }, [titleId, season, episode]);

  const variants = useMemo(() => probe?.variants ?? [], [probe]);

  const chooseDefault = (list: Variant[]) => {
    if (list.length === 0) return "";
    const max = settings?.maxHeight ?? 1080;
    const allowed = list.filter((v) => !v.height || v.height <= max);
    const pool = allowed.length ? allowed : list;
    return [...pool].sort(
      (a, b) => b.height - a.height || b.bandwidth - a.bandwidth,
    )[0].id;
  };

  const runProbe = async () => {
    if (!url.trim()) {
      setError("Вставьте ссылку");
      return;
    }
    setProbing(true);
    setError(undefined);
    try {
      const result = await Downloads.Probe(url.trim());
      setProbe(result);
      setVariantId(chooseDefault(result?.variants ?? []));
      if (!label.trim() && result?.suggestedName)
        setLabel(result.suggestedName);
    } catch (err) {
      setError(errorText(err));
    } finally {
      setProbing(false);
    }
  };

  const add = async () => {
    if (!url.trim()) {
      setError("Вставьте ссылку");
      return;
    }
    setSaving(true);
    setError(undefined);
    try {
      const selected = variants.find((v) => v.id === variantId) ?? variants[0];
      await Downloads.Add({
        headers: {},
        url: url.trim(),
        kind: probe?.kind ?? "",
        variant: selected ?? {
          id: "",
          kind: "",
          url: "",
          label: "",
          codecs: "",
          audioLang: "",
          audioUrl: "",
          subtitleUrl: "",
          height: 0,
          width: 0,
          bandwidth: 0,
        },
        titleId,
        season,
        episode,
        label: label.trim() || titleName || probe?.suggestedName || "",
        translation: "",
        conflict: "",
        sourceId: 0,
      });
      toast("Задача добавлена в загрузки", "ok");
      onClose();
    } catch (err) {
      setError(errorText(err));
    } finally {
      setSaving(false);
    }
  };

  return (
    <Modal
      title="Скачать"
      onClose={onClose}
      footer={
        <>
          <button className="btn ghost" onClick={onClose}>
            Отмена
          </button>
          <button className="btn primary" disabled={saving} onClick={add}>
            <Icon name="download" size={15} />{" "}
            {saving ? "Добавляем…" : "Скачать"}
          </button>
        </>
      }
    >
      {sources.length > 0 ? (
        <div style={{ marginBottom: 16 }}>
          <div className="label" style={{ marginBottom: 8 }}>
            Сохранённые источники
          </div>
          <div className="chips">
            {sources.map((s) => (
              <button
                key={s.id}
                className="chip"
                title={s.url}
                onClick={() => {
                  setUrl(s.url);
                  if (s.label) setLabel(s.label);
                  setProbe(null);
                }}
              >
                {s.kind === "subs" ? "Субтитры" : "Озвучка"} ·{" "}
                {s.label || "без названия"}
              </button>
            ))}
          </div>
        </div>
      ) : null}

      <div className="field" style={{ marginBottom: 14 }}>
        <span>Ссылка на видео (HLS, DASH или файл)</span>
        <input
          className="input"
          placeholder="https://…/master.m3u8"
          value={url}
          onChange={(e) => {
            setUrl(e.target.value);
            setProbe(null);
          }}
        />
      </div>

      <div className="inline" style={{ marginBottom: 14 }}>
        <button className="btn" disabled={probing} onClick={runProbe}>
          {probing ? "Проверяем…" : "Проверить ссылку"}
        </button>
        {probe ? (
          <span className="subtle">
            Тип: {probe.kind} · вариантов: {variants.length}
          </span>
        ) : null}
      </div>

      {variants.length > 1 ? (
        <div className="field" style={{ marginBottom: 14 }}>
          <span>Качество</span>
          <select
            className="select"
            value={variantId}
            onChange={(e) => setVariantId(e.target.value)}
          >
            {variants.map((v) => (
              <option key={v.id} value={v.id}>
                {v.label || v.id}
                {v.codecs ? ` · ${v.codecs}` : ""}
              </option>
            ))}
          </select>
        </div>
      ) : null}

      <div className="field" style={{ marginBottom: 14 }}>
        <span>Название файла</span>
        <input
          className="input"
          value={label}
          onChange={(e) => setLabel(e.target.value)}
        />
      </div>

      {error ? <div className="error-box">{error}</div> : null}
    </Modal>
  );
}
