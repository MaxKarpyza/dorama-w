import { Catalog, imageUrl } from "../api";
import { useApp } from "../context";
import { Empty, ErrorBox, PageLoader, Poster } from "../components";
import { useAsync } from "../hooks";
import { navigate } from "../router";

export default function PersonPage({ id }: { id: string }) {
  const { bump } = useApp();
  const { data, error, loading } = useAsync(
    () => Catalog.Person(id),
    [id, bump],
  );

  if (loading)
    return (
      <div className="page">
        <PageLoader />
      </div>
    );
  if (error)
    return (
      <div className="page">
        <ErrorBox text={error} />
      </div>
    );
  if (!data)
    return (
      <div className="page">
        <Empty title="Персона не найдена" />
      </div>
    );

  return (
    <div className="page">
      <div className="detail-columns">
        <div>
          <div className="page-head">
            <div style={{ display: "flex", gap: 22, alignItems: "center" }}>
              <div
                className="person-avatar"
                style={{ width: 120, height: 120 }}
              >
                {data.profilePath ? (
                  <img src={imageUrl(data.profilePath, "w185")} alt="" />
                ) : null}
              </div>
              <div>
                <h1 className="page-title">{data.name}</h1>
                <div className="subtle">
                  {[data.placeOfBirth, data.birthday]
                    .filter(Boolean)
                    .join(" · ")}
                </div>
              </div>
            </div>
          </div>
          {data.biography ? (
            <div className="panel" style={{ marginBottom: 26 }}>
              <div className="panel-title">Биография</div>
              <p
                style={{
                  margin: 0,
                  color: "var(--text-dim)",
                  whiteSpace: "pre-line",
                }}
              >
                {data.biography}
              </p>
            </div>
          ) : null}
          {(data.knownFor ?? []).length > 0 ? (
            <div className="section">
              <div className="section-head">
                <h2 className="section-title">Известен по</h2>
              </div>
              <div className="grid">
                {(data.knownFor ?? []).map((t) => (
                  <Poster
                    key={t.id}
                    title={t}
                    onClick={() =>
                      navigate(`/title/${encodeURIComponent(t.id)}`)
                    }
                  />
                ))}
              </div>
            </div>
          ) : null}
        </div>
        <aside className="aside-panel">
          <div className="panel">
            <div className="panel-title" style={{ fontSize: 16 }}>
              Данные
            </div>
            <div className="kv">
              <span>День рождения</span>
              <span>{data.birthday || "—"}</span>
            </div>
            <div className="kv">
              <span>Место рождения</span>
              <span>{data.placeOfBirth || "—"}</span>
            </div>
            {data.deathday ? (
              <div className="kv">
                <span>Дата смерти</span>
                <span>{data.deathday}</span>
              </div>
            ) : null}
          </div>
        </aside>
      </div>
    </div>
  );
}
