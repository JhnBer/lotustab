/// <reference types="vite/client" />

export {};

declare global {
  interface ImportMetaEnv {
    readonly VITE_SHOTS?: string;
  }
}

declare module "vue-router" {
  interface RouteMeta {
    title?: string;
  }
}

