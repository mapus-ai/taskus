// The board as GET /production/api/board returns it (internal/board, Snapshot).

export interface Snapshot {
  version: number;
  loaded_at: string;
  counters: Counters;
  columns: Column[];
  labels: LabelDef[];
  // The card added to the board last: the typing line opens with it.
  latest?: string;
}

export interface Counters {
  done: number;
  day: number;
  week: number;
  month: number;
}

export interface Column {
  status: string;
  title: string;
  count: number;
  cards: Card[];
}

export interface Card {
  id: string;
  number: number;
  repo?: string;
  title?: string;
  hidden?: boolean;
  priority: string;
  assignee?: string;
  labels?: string[];
  parent?: Ref;
  sub?: Progress;
}

export interface Ref {
  number: number;
  repo?: string;
}

export interface Progress {
  done: number;
  total: number;
}

export interface LabelDef {
  name: string;
  title: string;
  color: string;
}
