// https://nuxt.com/docs/api/configuration/nuxt-config
import tailwindcss from "@tailwindcss/vite";
export default defineNuxtConfig({
  ssr: false,
  devServer: {
    port: 6601,
  },
  experimental: {
    emitRouteChunkError: "automatic",
  },

  app: {
    head: {
      htmlAttrs: {
        lang: "en",
      },
      charset: "utf-8",
      viewport: "width=device-width, initial-scale=1",
      title: "AppServer Control Panel",
      titleTemplate: "%s - Deployberry",
      meta: [
        { name: "description", content: "Deployberry." },
        { name: "og:title", content: "Deployberry" },
        { name: "twitter:title", content: "Deployberry" },
        { name: "twitter:card", content: "summary_large_image" },
        { name: "og:image", content: "https://Deployberry.spotverge.com/logo.png" },
        { name: "twitter:image", content: "https://Deployberry.spotverge.com/logo.png" },
      ],
      link: [
        { rel: "icon", type: "image/png", href: "/icon.png" },
      ],
    },
  },

  css: ["@/styles.css"],
  icon: {
    mode: "css",
    cssLayer: "base",
  },
  runtimeConfig: {
    public: {
      BASE_URL: process.env.BASE_URL,
    },
  },

  imports: {
    dirs: ["store"],
  },

  modules: [
    "@nuxt/fonts",
    "nuxt-snackbar",
    "@pinia/nuxt",
    "@nuxt/icon",
  ],
  // Downloaded at build time and served by the panel itself
  fonts: {
    families: [{ name: "Open Sans", provider: "google", weights: ["300 800"], styles: ["normal", "italic"], subsets: ["latin"], global: true }],
  },
  compatibilityDate: "2024-11-04",
  vite: {
    plugins: [tailwindcss()],
  },
  nitro: {
    output: {
      publicDir: "./dist",
    },
  },
});
