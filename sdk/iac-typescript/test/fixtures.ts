import { app, db, environment, input, project, secret, type Resource } from "../src/index.ts";

export const cases: Record<string, () => Resource[]> = {
  "web-db": () => {
    const shop = project("shop");
    const pg = db("shop-db", { engine: "postgres", version: "16" }).in(shop);
    const web = app("web")
      .in(shop)
      .image("ghcr.io/acme/web:1.2.3")
      .port(3000)
      .replicas(2)
      .resources({ memory: "512Mi", cpu: 0.5 })
      .health({ readiness: { path: "/healthz", interval: "5s", timeout: "2s" } })
      .db(pg, { as: "DATABASE_URL" })
      .domain("shop.example.com")
      .env({ LOG_LEVEL: "info", STRIPE_KEY: secret("STRIPE_KEY") })
      .job("nightly-report", { schedule: "0 3 * * *", command: ["node", "scripts/report.js"], timeout: "10m" });
    return [shop, pg, web];
  },
  "multi-env": () => {
    const shop = project("shop");
    const prod = environment(shop, "production", { protected: true, env: { REGION: "eu" } });
    const pg = db("shop-db", { engine: "postgres", version: "16" }).in(shop);
    const web = app("shop-prod")
      .in(shop, "production")
      .image(`ghcr.io/acme/shop:${input("IMAGE_TAG")}`)
      .port(3000)
      .replicas(3)
      .tag("frontend")
      .db(pg)
      .domain("shop.example.com")
      .env({ LOG_LEVEL: "warn" });
    return [shop, prod, pg, web];
  },
  compose: () => {
    const shop = project("shop");
    const stack = app("shop").in(shop).compose("shop/compose.yaml", { profiles: ["web"], env: { SHOP_TITLE: "My shop", APP_SECRET: secret("APP_SECRET", { existing: true }) } });
    return [shop, stack];
  },
};
