// Types of the parts of github.com/juks/chernoff-faces the pages use; the
// module itself is plain JavaScript.
declare module "chernoff-faces" {
  export interface Rule {
    metric: string;
    domain?: [number, number];
    curve?: "linear" | "sqrt" | "log" | "square";
    range?: [number, number];
    invert?: boolean;
    smoothing?: number;
    values?: Record<string, string | null>;
    max?: number;
  }
  // A list: several metrics for one feature, the one furthest from calm is heard.
  export type Mapping = Record<string, Rule | Rule[]>;

  export interface MetricInput {
    code: string;
    label?: string;
    value: number;
    unit?: string;
    level?: string;
  }

  export interface FaceEvent {
    kind: string;
    valence: number;
    at?: string;
    label?: string;
  }

  export interface ReactionSettings {
    hold?: number;
    gap?: number;
    repeat?: number;
    stale?: number;
    threshold?: number;
    subject?: (kind: string) => string;
    onShow?: (r: { kind: string; valence: number; label?: string; count?: number }) => void;
  }

  export interface FaceOptions {
    style?: string;
    variant?: string;
    mapping?: Mapping;
    look?: { gender?: string; age?: string; seed?: number };
    params?: Record<string, number>;
    tooltips?: boolean;
    transitionMs?: number;
    label?: string;
    reactions?: ReactionSettings | false;
    life?: boolean | { blink?: number; glance?: boolean; yawn?: boolean; random?: () => number };
  }

  export type Verdict = "shown" | "pooled" | "repeat" | "stale" | "weak" | "invalid" | "off";

  export class Face {
    constructor(o: FaceOptions);
    mount(el: Element): this;
    update(metrics: MetricInput[]): void;
    react(event: FaceEvent): Verdict;
    destroy(): void;
  }

  export class MappingError extends Error {}
  export function checkMapping(mapping: Mapping): Mapping;
  export function apply(mapping: Mapping, metrics: Record<string, number | string>): Record<string, number | string | null>;
  export const EFFECTS: Record<string, unknown>;
}
