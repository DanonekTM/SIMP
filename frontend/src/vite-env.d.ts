/// <reference types="vite/client" />

interface ImportMetaEnv {
  /** Set by the release workflows / Dockerfile (e.g. "1.4.0"); "dev" for local builds. */
  readonly VITE_APP_VERSION: string;
}
