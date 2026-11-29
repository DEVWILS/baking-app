/// <reference types="vite/client" />

interface ImportMetaEnv {
  readonly VITE_DEMO_CUSTOMER_EMAIL?: string
  readonly VITE_DEMO_CUSTOMER_PASSWORD?: string
  readonly VITE_DEMO_ADMIN_EMAIL?: string
  readonly VITE_DEMO_ADMIN_PASSWORD?: string
  readonly VITE_SHOW_DEMO_ACCOUNTS?: string
}

interface ImportMeta {
  readonly env: ImportMetaEnv
}
