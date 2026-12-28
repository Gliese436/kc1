/** Words that both sides add to the tables. They must be the same as in Go. */
export interface Phrases {
  korean?: readonly string[];
  latin?: readonly string[];
  han?: readonly string[];
  japanese?: readonly string[];
}

export interface Options {
  phrases?: Phrases;
  /**
   * Returns the text of `hanzi.txt` for "hanzi", and otherwise of `models/<name>.txt`.
   * By default they are fetched from where this package is.
   */
  load?: (name: string) => Promise<string>;
}

export interface BatchMessage {
  id: string;
  user: string;
  country: string;
  gender: string;
  age: string;
  lang: string;
  text: string;
  ai: boolean;
  verified: boolean;
  wait: number | null;
  createdAtMs: number;
}

/** The context for a language code such as "en" or "zh-TW", 0 for one without a model. */
export function ctxFor(lang: string): number;

/**
 * Models are loaded when a message first needs them. Results come in the order of the
 * calls, also while one is loading.
 */
export class Decoder {
  constructor(options?: Options);
  /** Loads the models of languages ahead of time. */
  preload(langs: readonly string[]): Promise<void>;
  /** Decodes the output of EncodeText with the same context. */
  decodeText(ctx: number, data: Uint8Array): Promise<string>;
  /** Decodes the output of EncodeBatch. */
  decodeBatch(data: Uint8Array): Promise<BatchMessage[]>;
}
