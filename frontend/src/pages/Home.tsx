import type { Title } from "../../bindings/doramaw/internal/models/models.js";
import { Catalog, imageUrl } from "../api";
import { useApp } from "../context";
import { Empty, ErrorBox, Icon, PageLoader, SectionRow } from "../components";
import { useAsync } from "../hooks";
import { navigate } from "../router";

export default function HomePage() {
  const { bump, provider } = useApp();
  const { data, error, loading } = useAsync(() => Catalog.Home(), [bump]);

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

  const sections = data?.sections ?? [];
  const hero = sections[0]?.items?.[0];

  const openTitle = (t: Title) =>
    navigate(`/title/${encodeURIComponent(t.id)}`);

  return (
    <div className="page">
      {provider && !provider.hasToken ? (
        <div className="notice" style={{ marginBottom: 20 }}>
          {provider.notice}{" "}
          <a
            href="#/settings"
            onClick={(e) => {
              e.preventDefault();
              navigate("/settings");
            }}
          >
            Открыть настройки
          </a>
        </div>
      ) : null}

      {hero ? (
        <div className="hero">
          <div className="hero-bg">
            {hero.backdropPath ? (
              <img src={imageUrl(hero.backdropPath, "w1280")} alt="" />
            ) : null}
          </div>
          <div className="hero-body">
            {hero.posterPath ? (
              <div className="hero-poster">
                <img src={imageUrl(hero.posterPath, "w342")} alt="" />
              </div>
            ) : null}
            <div className="hero-info">
              <div className="hero-eyebrow">Сейчас в центре внимания</div>
              <h1 className="hero-title">{hero.name}</h1>
              <div className="hero-meta">
                {hero.firstAirDate ? (
                  <span>{hero.firstAirDate.slice(0, 4)}</span>
                ) : null}
                {hero.countries?.length ? (
                  <span>{hero.countries.join(" · ")}</span>
                ) : null}
                {hero.voteAverage > 0 ? (
                  <span>★ {hero.voteAverage.toFixed(1)}</span>
                ) : null}
                {hero.seasons > 0 ? <span>{hero.seasons} сез.</span> : null}
              </div>
              {hero.overview ? (
                <p className="hero-overview">{hero.overview}</p>
              ) : null}
              <div className="hero-actions">
                <button className="btn primary" onClick={() => openTitle(hero)}>
                  <Icon name="play" size={15} /> Открыть
                </button>
                <button
                  className="btn"
                  onClick={async () => {
                    try {
                      await navigator.clipboard.writeText(hero.name);
                    } catch {}
                  }}
                >
                  <Icon name="link" size={15} /> Скопировать название
                </button>
              </div>
            </div>
          </div>
        </div>
      ) : null}

      {sections.length === 0 && !hero ? (
        <Empty
          title="Каталог пуст"
          hint="Проверьте токен TMDB в настройках или повторите позже."
        />
      ) : (
        sections.map((section) => (
          <SectionRow key={section.id} section={section} onOpen={openTitle} />
        ))
      )}
    </div>
  );
}
