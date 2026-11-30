import { DATABASE_ENGINES, type DatabaseEngine, type Kind } from "./generated/schema.ts";
import { checkEnvLiteral, checkName } from "./guard.ts";
import type { Json } from "./yaml.ts";

export interface Document {
  version: 1;
  kind: Kind;
  metadata: { name: string };
  spec?: Json;
}

export interface Resource {
  readonly kind: Kind;
  readonly name: string;
  toDocument(): Document;
}

export type EnvValue = string | { [key: string]: Json };
export type Owner = string | { readonly name: string };

const ownerName = (o: Owner): string => (typeof o === "string" ? o : o.name);

// Plain placeholder resolved by the CLI at apply time, never a value.
export function input(name: string): string {
  if (!/^[A-Za-z_][A-Za-z0-9_]*$/.test(name)) throw new Error(`iac: input name ${JSON.stringify(name)} is not a valid variable name`);
  return `\${{ env.${name} }}`;
}

export function secret(name: string, opts: { existing?: boolean } = {}): { [key: string]: Json } {
  if (name === "") throw new Error("iac: secret name is empty");
  return opts.existing ? { secretRef: name, existing: true } : { secretRef: name };
}

function checkEnv(env: { [key: string]: EnvValue }): { [key: string]: Json } {
  const out: { [key: string]: Json } = {};
  for (const [k, v] of Object.entries(env)) {
    checkEnvLiteral(k, v);
    out[k] = v;
  }
  return out;
}

export class Project implements Resource {
  readonly kind = "Project" as const;
  readonly name: string;
  private vars: { [key: string]: Json } = {};
  constructor(name: string, opts: { env?: { [key: string]: EnvValue } } = {}) {
    checkName("Project", name);
    this.name = name;
    if (opts.env) this.vars = checkEnv(opts.env);
  }
  toDocument(): Document {
    const spec: { [key: string]: Json } = {};
    if (Object.keys(this.vars).length > 0) spec.env = this.vars;
    return { version: 1, kind: "Project", metadata: { name: this.name }, spec };
  }
}

export class Environment implements Resource {
  readonly kind = "Environment" as const;
  readonly project: Owner;
  readonly name: string;
  private opts: { protected?: boolean; env?: { [key: string]: EnvValue } };
  private vars: { [key: string]: Json } = {};
  constructor(project: Owner, name: string, opts: { protected?: boolean; env?: { [key: string]: EnvValue } } = {}) {
    checkName("Environment", name);
    this.project = project;
    this.name = name;
    this.opts = opts;
    if (opts.env) this.vars = checkEnv(opts.env);
  }
  toDocument(): Document {
    const spec: { [key: string]: Json } = { project: ownerName(this.project) };
    if (this.opts.protected !== undefined) spec.protected = this.opts.protected;
    if (Object.keys(this.vars).length > 0) spec.env = this.vars;
    return { version: 1, kind: "Environment", metadata: { name: this.name }, spec };
  }
}

export interface DatabaseOptions {
  engine: DatabaseEngine;
  version: string;
  pooler?: { enabled?: boolean; pool_size?: number; max_client_conn?: number };
}

export class Database implements Resource {
  readonly kind = "Database" as const;
  readonly name: string;
  private project?: string;
  private opts: DatabaseOptions;
  constructor(name: string, opts: DatabaseOptions) {
    checkName("Database", name);
    this.name = name;
    this.opts = opts;
    if (!(DATABASE_ENGINES as readonly string[]).includes(opts.engine)) throw new Error(`iac: unknown database engine ${JSON.stringify(opts.engine)}`);
    // Apply refuses engine or version changes later, so a default would be a trap.
    if (!opts.version) throw new Error(`iac: database ${name} needs an explicit version`);
  }
  in(project: Owner): this {
    this.project = ownerName(project);
    return this;
  }
  toDocument(): Document {
    const spec: { [key: string]: Json } = { engine: this.opts.engine, version: this.opts.version };
    if (this.project) spec.project = this.project;
    if (this.opts.pooler) spec.pooler = { ...this.opts.pooler };
    return { version: 1, kind: "Database", metadata: { name: this.name }, spec };
  }
}

export interface Health {
  readiness?: { path: string; interval?: string; timeout?: string };
  liveness?: { path: string; interval?: string; timeout?: string };
}

export class App implements Resource {
  readonly kind = "App" as const;
  private project?: string;
  private environment?: string;
  private imageRef?: string;
  private composeSpec?: { [key: string]: Json };
  private service: { [key: string]: Json } = {};
  private vars: { [key: string]: Json } = {};
  private domains: string[] = [];
  private jobs: Json[] = [];
  private tagList: string[] = [];

  readonly name: string;
  constructor(name: string) {
    checkName("App", name);
    this.name = name;
  }

  in(project: Owner, environment?: string): this {
    this.project = ownerName(project);
    if (environment !== undefined) this.environment = environment;
    return this;
  }
  image(ref: string): this {
    if (this.composeSpec) throw new Error(`iac: app ${this.name} cannot use both image and compose`);
    this.imageRef = ref;
    return this;
  }
  compose(path: string, opts: { profiles?: string[]; env?: { [key: string]: EnvValue } } = {}): this {
    if (this.imageRef) throw new Error(`iac: app ${this.name} cannot use both image and compose`);
    const c: { [key: string]: Json } = { path };
    if (opts.profiles) c.profiles = opts.profiles;
    if (opts.env) c.env = checkEnv(opts.env);
    this.composeSpec = c;
    return this;
  }
  port(n: number): this {
    this.service.port = n;
    return this;
  }
  replicas(n: number): this {
    this.service.replicas = n;
    return this;
  }
  resources(r: { memory?: string; cpu?: number }): this {
    this.service.resources = { ...r };
    return this;
  }
  health(h: Health): this {
    this.service.health = JSON.parse(JSON.stringify(h)) as Json;
    return this;
  }
  domain(host: string): this {
    this.domains.push(host);
    return this;
  }
  tag(name: string): this {
    this.tagList.push(name);
    return this;
  }
  env(vars: { [key: string]: EnvValue }): this {
    Object.assign(this.vars, checkEnv(vars));
    return this;
  }
  // Reference a database by name; the control plane fills the value at container create.
  db(database: Owner, opts: { as?: string; field?: string } = {}): this {
    const dbName = ownerName(database);
    if (!/^[a-z][a-z0-9-]*$/.test(dbName)) throw new Error(`iac: database reference ${JSON.stringify(dbName)} must match ^[a-z][a-z0-9-]*$`);
    this.vars[opts.as ?? "DATABASE_URL"] = { from: { database: dbName, field: opts.field ?? "url" } };
    return this;
  }
  job(name: string, opts: { schedule: string; command: string[]; timeout?: string }): this {
    this.jobs.push({ name, ...opts });
    return this;
  }
  // Escape hatch: any other service field the schema allows.
  extra(fields: { [key: string]: Json }): this {
    Object.assign(this.service, fields);
    return this;
  }

  toDocument(): Document {
    const spec: { [key: string]: Json } = {};
    if (this.project) spec.project = this.project;
    if (this.environment) spec.environment = this.environment;
    if (this.tagList.length > 0) spec.tags = [...this.tagList];
    if (this.composeSpec) {
      spec.compose = this.composeSpec;
    } else {
      if (!this.imageRef) throw new Error(`iac: app ${this.name} needs image(...) or compose(...)`);
      const svc: { [key: string]: Json } = { ...this.service, build: { type: "image", image: this.imageRef } };
      if (this.domains.length > 0) svc.domains = [...this.domains];
      if (Object.keys(this.vars).length > 0) svc.env = { ...this.vars };
      if (this.jobs.length > 0) svc.jobs = [...this.jobs];
      spec.service = svc;
    }
    return { version: 1, kind: "App", metadata: { name: this.name }, spec };
  }
}

export const project = (name: string, opts?: { env?: { [key: string]: EnvValue } }): Project => new Project(name, opts);
export const environment = (p: Owner, name: string, opts?: { protected?: boolean; env?: { [key: string]: EnvValue } }): Environment => new Environment(p, name, opts);
export const db = (name: string, opts: DatabaseOptions): Database => new Database(name, opts);
export const app = (name: string): App => new App(name);

class Raw implements Resource {
  readonly kind: Kind;
  readonly name: string;
  private spec?: Json;
  constructor(kind: Kind, name: string, spec?: Json) {
    checkName(kind, name);
    this.kind = kind;
    this.name = name;
    this.spec = spec;
  }
  toDocument(): Document {
    return { version: 1, kind: this.kind, metadata: { name: this.name }, ...(this.spec === undefined ? {} : { spec: this.spec }) };
  }
}

// For kinds without a builder yet; the server schema still validates the result.
export const raw = (kind: Kind, name: string, spec?: Json): Resource => new Raw(kind, name, spec);
