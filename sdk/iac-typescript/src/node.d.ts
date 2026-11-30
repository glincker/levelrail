// Minimal ambient types so the package builds without @types/node.
declare module "node:fs" {
  export function mkdirSync(path: string, opts?: { recursive?: boolean }): void;
  export function writeFileSync(path: string, data: string): void;
  export function lstatSync(path: string): { isSymbolicLink(): boolean };
  export function existsSync(path: string): boolean;
}
declare module "node:path" {
  export function resolve(...parts: string[]): string;
  export function join(...parts: string[]): string;
  export function dirname(p: string): string;
  export const sep: string;
}
declare const process: {
  env: Record<string, string | undefined>;
  stdout: { write(s: string): unknown };
};
