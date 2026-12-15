import pluginVue from "eslint-plugin-vue";

export default [
  { ignores: [".nuxt/", ".output/", "dist/", "node_modules/"] },
  ...pluginVue.configs["flat/essential"],
  {
    rules: {
      // Nuxt names pages and layouts after their files, such as index.vue
      "vue/multi-word-component-names": "off",
    },
  },
];
