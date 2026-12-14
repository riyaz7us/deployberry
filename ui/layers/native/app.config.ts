// legacy/native: links to the native pages of this layer. They are joined with the links in
// ui/app.config.ts and sorted by `order`.
export default defineAppConfig({
  nav: [
    { name: "AppRunner", url: "/registry", icon: "mdi:package-variant", order: 15 },
    { name: "SQL Manager", url: "/sqlmanager", icon: "skill-icons:mysql-dark", order: 60 },
    { name: "Process Manager", url: "/oxmgr", icon: "fluent:server-play-20-filled", order: 70 },
    { name: "Languages", url: "/languages", icon: "mdi:code-block-braces", order: 80 },
    { name: "Databases", url: "/databases", icon: "mdi:database", order: 85 },
  ],
  dashboard: [
    { group: "Apps and Files", name: "Process Manager", url: "/oxmgr", icon: "fluent:server-play-20-filled", order: 22 },
    { group: "Programming Tools", name: "Languages", url: "/languages", icon: "mdi:code-block-braces", order: 30 },
    { group: "Programming Tools", name: "Databases", url: "/databases", icon: "mdi:database", order: 31 },
  ],
});
