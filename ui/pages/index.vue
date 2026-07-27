<template>
  <div class="p-4">
    <div class="grid grid-cols-12 gap-4">
      <section class="col-span-12 lg:col-span-9">
        <!-- Quick Apps -->

        <h1 class="text-xl mt-4 font-light">Quick Install</h1>
        <div class="grid gap-3 items-start grid-cols-1 sm:grid-cols-2 md:grid-cols-3">
          <nuxt-link v-for="(l, li) in favourites" :key="li"
            class="p-4 h-fit card card-bordered bg-base-200 hover:bg-base-300 transition-colors"
            :to="'/registry/' + l.slug">
            <span class="text-lg flex items-center">
              <Icon size="40" :name="l.icon" />&emsp;{{ l.name }}
            </span>
          </nuxt-link>
        </div>
        <!-- Navigation Links -->
        <div class="space-y-4" v-for="(l, li) in links" :key="li">
          <h1 class="text-xl mt-4 font-light">{{ l.subheader }}</h1>
          <div class="grid gap-3 items-start grid-cols-1 sm:grid-cols-2">
            <nuxt-link v-for="(l, li) in l.children" :key="li"
              class="p-4 h-fit card card-bordered bg-base-200 hover:bg-base-300 transition-colors" :to="l.url">
              <span class="text-lg flex items-center">
                <Icon size="40" :name="l.icon" />&emsp;{{ l.name }}
              </span>
            </nuxt-link>
          </div>
        </div>
      </section>
      <!-- Compact Stats Column -->
      <aside class="col-span-12 lg:col-span-3 card card-bordered bg-base-100 space-y-3" v-if="stats">
        <!-- CPU Usage -->
        <div class="p-3 card">
          <div class="flex items-center justify-between mb-2">
            <div class="flex items-center">
              <Icon name="mdi:cpu-64-bit" size="16" class="mr-1" />
              <span class="text-sm font-medium">CPU Usage</span>
            </div>
            <span class="text-xs text-base-content/70">{{ (stats.cpu || 0).toFixed(1) }}%</span>
          </div>
          <!-- CPU Live Chartist Chart -->
          <div ref="cpuChartRef" class="ct-chart cpu-chart h-16 w-full mt-1"></div>
        </div>

        <!-- Memory Usage -->
        <div class="p-3 card">
          <div class="flex items-center justify-between mb-2">
            <div class="flex items-center">
              <div :style="{ color: getUsageBackground(stats.memory) }">
                <span class="text-6xl italic font-black">{{ (stats.memory || 0).toFixed(1) }}</span>&nbsp;<span
                  class="text-xs text-base-content/70">% RAM used</span>
              </div>
            </div>
          </div>
          <!-- Memory Live Chartist Chart -->
          <div ref="ramChartRef" class="ct-chart ram-chart h-16 w-full mt-1"></div>
        </div>

        <!-- Disk Usage -->
        <div class="p-3 card" v-if="stats.disk_usage !== undefined">
          <!-- Disk Progress Bar -->
          <div class="w-full bg-black text-white rounded-sm overflow-hidden">
            <div class="h-full px-2 flex items-center justify-between transition-all duration-500"
              :style="{ width: '100%', background: getUsageBackground(stats.disk_usage) }">
              <span class="text-sm font-medium flex items-center">
                <Icon name="mdi:harddisk" size="16" class="mr-1" /> Disk
              </span>
              <span class="text-xs">{{ (stats.disk_usage || 0).toFixed(1) }}%</span>
            </div>
          </div>
        </div>

        <!-- System Info -->
        <div
          class="p-4 card bg-gradient-to-br from-base-100 to-base-200 border border-base-300 shadow-lg hover:shadow-xl transition-all duration-300">
          <h3 class="text-sm font-medium mb-4 flex items-center bg-base-200/50 p-2 rounded-lg">
            <Icon name="mdi:information-outline" size="20" class="mr-2" />
            <span class="text-content">System Information</span>
          </h3>
          <div class="grid grid-cols-3 gap-3">
            <!-- RAM -->
            <div class="text-center p-1 rounded-lg bg-base-200/30 hover:bg-base-200/50 transition-all">
              <div class="text-4xl font-bold text-content-base">{{ ((stats.total_memory || 0) / 1024).toFixed(1) }}
              </div>
              <div class="text-[10px] font-medium text-base-content/60">GB RAM</div>
            </div>

            <!-- CPU -->
            <div class="text-center p-1 rounded-lg bg-base-200/30 hover:bg-base-200/50 transition-all">
              <div class="text-4xl font-bold text-content-base">{{ stats.cpu_cores || 1 }}</div>
              <div class="text-[10px] font-medium text-base-content/60">CPU CORES</div>
            </div>

            <!-- Storage -->
            <div class="text-center p-1 rounded-lg bg-base-200/30 hover:bg-base-200/50 transition-all">
              <div class="text-4xl font-bold text-content-base">{{ ((stats.disk_total || 0) / 1024).toFixed(1) }}</div>
              <div class="text-[10px] font-medium text-base-content/60">GB STORAGE</div>
            </div>
          </div>
        </div>
      </aside>
    </div>
  </div>
</template>

<script setup>
useHead({ title: 'Dashboard' })
const links = [
  {
    subheader: "Web Server Management",
    children: [
      { name: "Nginx Manager", url: "/nginxmanager", icon: "skill-icons:nginx" },
      { name: "Caddy Manager", url: "/caddymanager", icon: "mdi:web-plus" },
    ],
  },
  {
    subheader: "Apps, Files, and Processes",
    children: [
      { name: "Applications", url: "/applications", icon: "mdi:package-variant" },
      { name: "File Manager", url: "/filemanager", icon: "fluent:folder-open-vertical-24-filled" },
      { name: "Process Manager", url: "/pm2", icon: "skill-icons:nodejs-dark" },
    ],
  },
  {
    subheader: "Programming Tools",
    children: [
      { name: "Languages", url: "/languages", icon: "mdi:code-block-braces" },
      { name: "Databases", url: "/databases", icon: "mdi:database" },
    ],
  },
];

const favourites = [
  {
    slug: "ghost",
    name: "Ghost",
    icon: "jam:ghost-org",
    description: "Professional open-source publishing platform",
  },
  {
    slug: "umami",
    name: "Umami Analytics",
    icon: "simple-icons:umami",
    description: "Privacy-focused open-source web analytics",
  },
  {
    slug: "laravel",
    name: "Laravel",
    icon: "mdi:laravel",
    description: "PHP web application framework",
  },
  {
    slug: "wordpress",
    name: "WordPress",
    icon: "mdi:wordpress",
    description: "Open-source CMS powering 40% of the web",
  },
  {
    slug: "erpnext",
    name: "ERP Next",
    icon: "simple-icons:erpnext",
    description: "Powerful Open Source ERP Solution",
    tags: ["erp", "python"],
  },
];

const stats = ref({
  cpu: 0,
  memory: 0,
  disk_usage: 0,
  total_memory: 0,
  cpu_cores: 1,
  disk_total: 0
});
const intv = ref(null);
let statsConnection = null;

const maxPoints = 20;
const cpuHistory = ref(Array(maxPoints).fill(0));
const ramHistory = ref(Array(maxPoints).fill(0));

const cpuChartRef = ref(null);
const ramChartRef = ref(null);
let cpuChart = null;
let ramChart = null;

onMounted(async () => {
  try {
    const { LineChart, Interpolation } = await import('chartist');

    const options = {
      low: 0,
      high: 100,
      showArea: true,
      showPoint: false,
      fullWidth: true,
      chartPadding: { top: 4, right: 0, bottom: 0, left: 0 },
      axisX: {
        showGrid: false,
        showLabel: false,
        offset: 0
      },
      axisY: {
        showGrid: true,
        showLabel: false,
        offset: 0
      },
      lineSmooth: Interpolation.cardinal({
        tension: 0.2
      })
    };

    if (cpuChartRef.value) {
      cpuChart = new LineChart(cpuChartRef.value, {
        series: [cpuHistory.value]
      }, options);
    }

    if (ramChartRef.value) {
      ramChart = new LineChart(ramChartRef.value, {
        series: [ramHistory.value]
      }, options);
    }
  } catch (err) {
    console.error("Failed to initialize Chartist charts:", err);
  }

  getStats();
});

function getStats() {
  if (statsConnection) {
    statsConnection.close();
  }

  statsConnection = useNuxtApp().$sseConnect(
    "stats",
    (dataStr) => {
      try {
        const data = JSON.parse(dataStr);
        stats.value = data;

        const cpuVal = typeof data.cpu === 'number' ? data.cpu : 0;
        const memVal = typeof data.memory === 'number' ? data.memory : 0;

        cpuHistory.value.push(cpuVal);
        if (cpuHistory.value.length > maxPoints) cpuHistory.value.shift();

        ramHistory.value.push(memVal);
        if (ramHistory.value.length > maxPoints) ramHistory.value.shift();

        if (cpuChart) {
          cpuChart.update({ series: [cpuHistory.value] });
        }
        if (ramChart) {
          ramChart.update({ series: [ramHistory.value] });
        }
      } catch (e) {
        console.error("Error parsing stats data:", e);
      }
    },
    (err) => {
      console.error("Error with stats SSE connection:", err);
    }
  );
}

function getUsageBackground(usage) {
  let color = "#00ff00";
  if (usage > 50) {
    color = "#Ffbf00";
  }
  if (usage > 80) {
    color = "#FFA500";
  }
  if (usage > 90) {
    color = "#f00";
  }

  return `linear-gradient(90deg, ${color} 0%, transparent ${Math.ceil(usage || 0).toFixed()}%)`;
}

onBeforeUnmount(() => {
  if (statsConnection) {
    statsConnection.close();
  }
  if (cpuChart) {
    cpuChart.detach();
  }
  if (ramChart) {
    ramChart.detach();
  }
  clearInterval(intv.value);
});
</script>

<style>
@import 'chartist/dist/index.css';

/* CPU Chart Styling */
.cpu-chart .ct-series-a .ct-line {
  stroke: #3b82f6;
  stroke-width: 2px;
}
.cpu-chart .ct-series-a .ct-area {
  fill: #3b82f6;
  fill-opacity: 0.2;
}

/* RAM Chart Styling */
.ram-chart .ct-series-a .ct-area {
  fill: #a855f7;
  fill-opacity: 0.2;
}
.ram-chart .ct-series-a .ct-line {
  stroke: #a855f7;
  stroke-width: 2px;
}

.ct-chart {
  overflow: hidden;
}

.ct-grid {
  stroke: rgba(255, 255, 255, 0.08);
  stroke-dasharray: 3px;
}
</style>
