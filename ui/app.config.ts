// Sidebar and dashboard links. Nuxt layers that add pages (such as the native layer of the
// legacy/native release) add entries in their own app.config.ts; arrays from layers are joined,
// and `order` decides the position.
export default defineAppConfig({
  nav: [
    { name: "Dashboard", url: "/", icon: "mdi:view-dashboard", order: 0 },
    { name: "File Manager", url: "/filemanager", icon: "fluent:folder-open-vertical-24-filled", order: 10 },
    { name: "App Registry", url: "/containerapps", icon: "mdi:docker", order: 20 },
    { name: "Applications", url: "/applications", icon: "mdi:package-variant", order: 30 },
    { name: "Backups", url: "/backups", icon: "mdi:backup-restore", order: 40 },
    { name: "Caddy Manager", url: "/caddymanager", icon: "mdi:web-plus", order: 50 },
    { name: "Firewall", url: "/firewall", icon: "mdi:wall-fire", order: 90 },
  ],
  // Dashboard cards, shown under their group's heading; a group's position is that of its first card
  dashboard: [
    { group: "Web Server Management", name: "Caddy Manager", url: "/caddymanager", icon: "mdi:web-plus", order: 10 },
    { group: "Web Server Management", name: "Firewall", url: "/firewall", icon: "mdi:wall-fire", order: 11 },
    { group: "Apps and Files", name: "Applications", url: "/applications", icon: "mdi:package-variant", order: 20 },
    { group: "Apps and Files", name: "File Manager", url: "/filemanager", icon: "fluent:folder-open-vertical-24-filled", order: 21 },
    { group: "Apps and Files", name: "Backups", url: "/backups", icon: "mdi:backup-restore", order: 22 },
  ],
});
