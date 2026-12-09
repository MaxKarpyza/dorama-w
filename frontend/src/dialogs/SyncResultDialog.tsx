import type { LibrarySyncResult } from "../../bindings/doramaw/internal/models/models.js";
import { imageUrl } from "../api";
import { Empty, Icon, Modal } from "../components";
import { navigate } from "../router";

export default function SyncResultDialog({
  result,
  onClose,
}: {
  result: LibrarySyncResult;
  onClose: () => void;
}) {
  const items = result.items ?? [];

  const open = (titleId: string) => {
    navigate(`/title/${encodeURIComponent(titleId)}`);
    onClose();
  };

  return (
    <Modal
      title="Синхронизация библиотеки с каталогом"
      onClose={onClose}
      footer={
        <button className="btn primary" onClick={onClose}>
          <Icon name="check" size={15} /> Закрыть
        </button>
      }
    >
      <div className="subtle" style={{ marginBottom: 12 }}>
        Проверено групп: {result.groups} · найдено совпадений: {result.matched}
      </div>

      {items.length === 0 ? (
        <Empty
          title="Совпадений нет"
          hint="Непривязанных сериалов, похожих на каталог, не нашлось."
        />
      ) : (
        <div style={{ maxHeight: 360, overflowY: "auto", marginBottom: 12 }}>
          {items.map((item) => {
            const missing = item.missingEpisodes ?? [];
            const more = item.episodesMissing - missing.length;
            return (
              <button
                key={`${item.titleId}:${item.folder}`}
                className="list-row"
                style={{
                  width: "100%",
                  background: "transparent",
                  border: 0,
                  color: "inherit",
                  textAlign: "left",
                }}
                onClick={() => open(item.titleId)}
              >
                <div className="list-thumb">
                  {item.poster ? (
                    <img src={imageUrl(item.poster, "w185")} alt="" />
                  ) : null}
                </div>
                <div style={{ minWidth: 0 }}>
                  <div className="list-title">
                    {item.name} → {item.titleName}
                  </div>
                  <div className="list-sub">
                    {[
                      `Совпадение ${Math.round(item.score * 100)}%`,
                      `привязано ${item.attached} ${
                        item.attached === 1
                          ? "файл"
                          : item.attached < 5
                            ? "файла"
                            : "файлов"
                      }`,
                    ].join(" · ")}
                  </div>
                  {item.episodesChecked ? (
                    <div className="list-sub">
                      Серий: {item.episodesPresent} из {item.episodesTotal}
                    </div>
                  ) : null}
                  {item.episodesChecked && item.episodesMissing > 0 ? (
                    <div
                      style={{
                        display: "flex",
                        gap: 6,
                        flexWrap: "wrap",
                        marginTop: 6,
                      }}
                    >
                      {missing.map((ep) => (
                        <span key={ep} className="badge">
                          {ep}
                        </span>
                      ))}
                      {more > 0 ? (
                        <span className="badge">…и ещё {more}</span>
                      ) : null}
                    </div>
                  ) : null}
                </div>
                <Icon name="chevronRight" size={16} />
              </button>
            );
          })}
        </div>
      )}
    </Modal>
  );
}
