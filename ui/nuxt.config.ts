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
        { charset: "utf-8" },
        { name: "viewport", content: "width=device-width, initial-scale=1" },
        {
          name: "description",
          content: "Deployberry.",
        },
        { name: "og:title", content: "Deployberry" },
        { name: "twitter:title", content: "Deployberry" },
        { name: "twitter:card", content: "summary_large_image" },
        {
          name: "og:title",
          content: "Deployberry",
        },
        {
          name: "twitter:title",
          content: "Deployberry",
        },
        { name: "og:image", content: "https://Deployberry.spotverge.com/logo.png" },
        { name: "twitter:image", content: "https://Deployberry.spotverge.com/logo.png" },
      ],
      link: [
        { rel: "icon", type: "image/png", href: "/icon.png" },
      ],
      script: [
        //{ hid: "stripe", src: "https://js.stripe.com/v3/", defer: true, async: true },
        //{ hid: "umami", src: "https://analytics.eu.umami.is/script.js", "data-website-id": "", defer: true, async: true },
      ],
    },
  },

  css: ["@/styles.scss", "@/styles.css"],
  icon: {
    mode: "css",
    cssLayer: "base",
  },
  runtimeConfig: {
    public: {
      BASE_URL: process.env.BASE_URL,
      MEDIA_URL: process.env.MEDIA_URL,
      BACKEND_URL: process.env.BACKEND_URL,
    },
  },

  imports: {
    dirs: ["store"],
  },

  modules: [
    "@nuxt/fonts",
    "nuxt-snackbar",
    "@pinia/nuxt", //"@vite-pwa/nuxt",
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
