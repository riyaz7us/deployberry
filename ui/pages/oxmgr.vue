<template>
  <div class="px-4 py-3 sm:px-6 sm:py-4 space-y-6 sm:space-y-8">
    <div class="space-y-4">
      <div class="flex items-center justify-between flex-wrap gap-3">
        <div class="flex items-center gap-3">
          <div class="w-10 h-10 rounded-xl bg-primary/10 text-primary flex items-center justify-center">
            <Icon name="fluent:server-play-20-filled" size="24" />
          </div>
          <div>
            <h1 class="text-xl font-bold text-base-content">Process Manager (Oxmgr)</h1>
            <p class="text-xs text-base-content/60">Runs and supervises your applications</p>
          </div>
        </div>

        <div v-if="oxmgrInstalled && oxmgrVersion" class="badge badge-sm badge-outline font-mono gap-1.5 py-2.5 px-3">
          <span class="w-2 h-2 rounded-full bg-success"></span>
          <span>{{ oxmgrVersion }}</span>
        </div>
      </div>

      <!-- Oxmgr Installation Status Card -->
      <div v-if="!oxmgrInstalled && !loadingInstallCheck" class="card bg-base-200 border border-error/30 p-5 space-y-4">
        <div class="flex items-center gap-3 text-error">
          <Icon name="fluent:error-circle-24-filled" size="24" />
          <div>
            <h3 class="font-bold text-base">Oxmgr is not installed on this system</h3>
            <p class="text-xs opacity-80 mt-0.5">Oxmgr keeps your applications running and restarts them after a crash or reboot.</p>
          </div>
        </div>

        <div class="flex flex-wrap items-center gap-3 pt-2">
          <button @click="installOxmgr" class="btn btn-sm btn-primary gap-2" :disabled="installingOxmgr">
            <Icon v-if="installingOxmgr" name="fluent:spinner-ios-20-filled" size="18" class="animate-spin" />
            <Icon v-else name="fluent:arrow-download-20-filled" size="18" />
            <span>{{ installingOxmgr ? 'Installing Oxmgr...' : 'Install Oxmgr Now' }}</span>
          </button>
        </div>
      </div>

      <!-- Loading State -->
      <div v-if="loadingInstallCheck" class="flex items-center gap-2 text-base-content/70 py-4">
        <Icon name="fluent:spinner-ios-20-filled" size="20" class="animate-spin text-primary" />
        <span class="text-sm">Checking Oxmgr installation...</span>
      </div>

      <!-- Oxmgr Controls & Process List -->
      <div v-if="oxmgrInstalled" class="space-y-5">
        <!-- Global Toolbar -->
        <div class="flex flex-wrap items-center justify-between gap-3 bg-base-200 p-3 rounded-xl border border-base-300">
          <div class="flex flex-wrap gap-2">
            <button @click="refreshProcesses" class="btn btn-sm btn-outline gap-2" :disabled="loading">
              <Icon name="fluent:arrow-clockwise-20-filled" size="16" :class="{ 'animate-spin': loading }" />
              <span>Refresh</span>
            </button>
            <button @click="startAllProcesses" class="btn btn-sm btn-success btn-outline gap-2" :disabled="loading">
              <Icon name="fluent:play-20-filled" size="16" />
              <span>Start All</span>
            </button>
            <button @click="stopAllProcesses" class="btn btn-sm btn-error btn-outline gap-2" :disabled="loading">
              <Icon name="fluent:stop-20-filled" size="16" />
              <span>Stop All</span>
            </button>
            <button @click="restartAllProcesses" class="btn btn-sm btn-warning btn-outline gap-2" :disabled="loading">
              <Icon name="fluent:arrow-repeat-all-20-filled" size="16" />
              <span>Restart All</span>
            </button>
          </div>

          <button @click="showCreateDialog = true" class="btn btn-sm btn-primary gap-2">
            <Icon name="fluent:add-20-filled" size="16" />
            <span>New Process</span>
          </button>
        </div>

        <!-- Process List -->
        <div class="space-y-3">
          <div class="flex items-center justify-between">
            <h2 class="text-sm font-bold uppercase tracking-wider text-base-content/70">
              Processes ({{ processes.length }})
            </h2>
          </div>

          <!-- Loading state -->
          <div v-if="loading && processes.length === 0" class="flex flex-col items-center justify-center py-12 bg-base-200 rounded-xl border border-base-300">
            <Icon name="fluent:spinner-ios-20-filled" size="32" class="animate-spin text-primary" />
            <span class="mt-3 text-sm text-base-content/60 font-medium">Loading Oxmgr processes...</span>
          </div>

          <!-- Empty state -->
          <div v-else-if="processes.length === 0" class="text-center py-12 bg-base-200 rounded-xl border border-base-300 space-y-3">
            <div class="w-12 h-12 rounded-full bg-base-300 text-base-content/40 flex items-center justify-center mx-auto">
              <Icon name="fluent:tray-item-remove-24-filled" size="24" />
            </div>
            <div>
              <p class="font-bold text-base text-base-content">No Processes Yet</p>
              <p class="text-xs text-base-content/50 mt-1">Start an application or create a new process to monitor it here.</p>
            </div>
            <button @click="showCreateDialog = true" class="btn btn-sm btn-primary gap-2 mt-2">
              <Icon name="fluent:add-20-filled" size="16" />
              <span>Create Process</span>
            </button>
          </div>

          <!-- Process Cards -->
          <div v-else class="space-y-3">
            <div v-for="proc in processes" :key="proc.id ?? proc.name"
              class="p-4 rounded-xl border border-base-300 bg-base-200/60 hover:bg-base-200 transition-colors shadow-xs">
              <div class="flex flex-col sm:flex-row sm:items-center justify-between gap-3 mb-3 pb-3 border-b border-base-300/40">
                <div class="flex items-center gap-3 min-w-0">
                  <!-- Status Indicator -->
                  <div class="relative flex items-center justify-center shrink-0">
                    <span :class="['w-3 h-3 rounded-full', getStatusColor(proc.status)]"></span>
                    <span v-if="isOnline(proc.status)"
                      class="absolute w-3 h-3 rounded-full bg-success animate-ping opacity-60"></span>
                  </div>

                  <div class="truncate">
                    <div class="flex items-center gap-2 flex-wrap">
                      <span class="font-bold text-base-content text-sm sm:text-base truncate">{{ proc.name }}</span>
                      <span v-if="proc.id !== undefined" class="badge badge-sm badge-neutral font-mono text-[10px]">
                        ID: {{ proc.id }}
                      </span>
                      <span v-if="proc.pid" class="badge badge-sm badge-ghost font-mono text-[10px]">
                        PID: {{ proc.pid }}
                      </span>
                    </div>
                  </div>
                </div>

                <!-- Process Action Buttons -->
                <div class="flex items-center gap-1.5 justify-end flex-wrap">
                  <button v-if="!isOnline(proc.status)" @click="startProcess(proc)"
                    class="btn btn-xs btn-success gap-1" :disabled="loading">
                    <Icon name="fluent:play-16-filled" size="14" />
                    <span>Start</span>
                  </button>
                  <button v-if="isOnline(proc.status)" @click="stopProcess(proc)"
                    class="btn btn-xs btn-error gap-1" :disabled="loading">
                    <Icon name="fluent:stop-16-filled" size="14" />
                    <span>Stop</span>
                  </button>
                  <button @click="restartProcess(proc)" class="btn btn-xs btn-warning gap-1" :disabled="loading">
                    <Icon name="fluent:arrow-clockwise-16-filled" size="14" />
                    <span>Restart</span>
                  </button>
                  <button @click="viewLogs(proc)" class="btn btn-xs btn-outline gap-1" :disabled="loading">
                    <Icon name="fluent:document-text-16-filled" size="14" />
                    <span>Logs</span>
                  </button>
                  <button @click="deleteProcess(proc)" class="btn btn-xs btn-ghost text-error hover:bg-error/10 gap-1" :disabled="loading">
                    <Icon name="fluent:delete-16-filled" size="14" />
                    <span>Delete</span>
                  </button>
                </div>
              </div>

              <!-- Process Metrics Grid -->
              <div class="grid grid-cols-2 sm:grid-cols-4 gap-3 text-xs">
                <div class="bg-base-100/60 p-2.5 rounded-lg border border-base-300/40">
                  <span class="text-base-content/50 block font-medium">Status</span>
                  <span :class="['font-bold capitalize mt-0.5 block', getStatusTextColor(proc.status)]">
                    {{ proc.status || 'Unknown' }}
                  </span>
                </div>
                <div class="bg-base-100/60 p-2.5 rounded-lg border border-base-300/40">
                  <span class="text-base-content/50 block font-medium">Memory</span>
                  <span class="font-bold text-base-content font-mono mt-0.5 block">
                    {{ formatMemory(proc.memory_bytes) }}
                  </span>
                </div>
                <div class="bg-base-100/60 p-2.5 rounded-lg border border-base-300/40">
                  <span class="text-base-content/50 block font-medium">CPU</span>
                  <span class="font-bold text-base-content font-mono mt-0.5 block">
                    {{ (proc.cpu_percent || 0).toFixed(1) }}%
                  </span>
                </div>
                <div class="bg-base-100/60 p-2.5 rounded-lg border border-base-300/40">
                  <span class="text-base-content/50 block font-medium">Uptime</span>
                  <span class="font-bold text-base-content font-mono mt-0.5 block">
                    {{ formatUptime(proc) }}
                  </span>
                </div>
              </div>

              <!-- Command / Script Footprint -->
              <div v-if="proc.command" class="mt-2.5 pt-2 border-t border-base-300/40 text-xs flex items-center gap-2">
                <span class="text-base-content/50 font-medium shrink-0">Command:</span>
                <code class="text-base-content/80 font-mono bg-base-100 px-2 py-0.5 rounded border border-base-300/50 truncate">
                  {{ proc.command }}
                </code>
              </div>
              <div v-if="proc.last_error && !isOnline(proc.status)" class="mt-2.5 text-xs text-error">
                <span class="font-medium">Last error:</span>
                <pre class="mt-1 whitespace-pre-wrap font-mono max-h-32 overflow-y-auto">{{ proc.last_error }}</pre>
              </div>
            </div>
          </div>
        </div>
      </div>
    </div>

    <!-- Create Process Modal -->
    <NativeDialog v-model="showCreateDialog">
      <div class="space-y-4 w-full max-w-md">
        <div class="flex items-center justify-between pb-3 border-b border-base-300">
          <div class="flex items-center gap-2">
            <div class="w-8 h-8 rounded-lg bg-primary/10 text-primary flex items-center justify-center">
              <Icon name="fluent:add-circle-20-filled" size="20" />
            </div>
            <h2 class="text-base-content font-bold text-base">Create New Oxmgr Process</h2>
          </div>
          <button @click="showCreateDialog = false" class="btn btn-ghost btn-xs btn-circle">
            <Icon name="fluent:dismiss-16-filled" size="16" />
          </button>
        </div>

        <div class="space-y-3 text-xs">
          <NativeTextField v-model="newProcess.name" label="Process Name" placeholder="e.g. erpgulf-app" />
          <NativeTextField v-model="newProcess.script" label="Command / Script" placeholder="e.g. bench start or /home/panel_apps/app/server.js" />
          <NativeTextField v-model="newProcessArgs" label="Arguments (Optional)" placeholder="e.g. --port 8000" />
        </div>

        <div class="flex gap-2.5 justify-end pt-3 border-t border-base-300">
          <button @click="showCreateDialog = false" class="btn btn-sm btn-ghost">Cancel</button>
          <button @click="createProcess" class="btn btn-sm btn-primary gap-1.5"
            :disabled="!newProcess.name || !newProcess.script || loading">
            <Icon name="fluent:checkmark-16-filled" size="16" />
            <span>Create Process</span>
          </button>
        </div>
      </div>
    </NativeDialog>

    <!-- Logs Viewer Modal -->
    <NativeDialog v-model="showLogsDialog">
      <div class="space-y-3 w-full max-w-3xl">
        <div class="flex items-center justify-between pb-3 border-b border-base-300">
          <div class="flex items-center gap-2">
            <div class="w-8 h-8 rounded-lg bg-info/10 text-info flex items-center justify-center">
              <Icon name="fluent:document-text-20-filled" size="20" />
            </div>
            <div>
              <h2 class="text-base-content font-bold text-sm sm:text-base">Logs: {{ activeLogProcessName }}</h2>
              <p class="text-[11px] text-base-content/50 font-mono">Recent stdout & stderr</p>
            </div>
          </div>

          <div class="flex items-center gap-2">
            <button @click="fetchLogs(activeLogProcessName)" class="btn btn-xs btn-outline gap-1" :disabled="loadingLogs">
              <Icon name="fluent:arrow-clockwise-16-filled" size="14" :class="{ 'animate-spin': loadingLogs }" />
              <span>Refresh</span>
            </button>
            <button @click="copyLogs" class="btn btn-xs btn-ghost gap-1">
              <Icon name="fluent:copy-16-filled" size="14" />
              <span>Copy</span>
            </button>
            <button @click="showLogsDialog = false" class="btn btn-ghost btn-xs btn-circle">
              <Icon name="fluent:dismiss-16-filled" size="16" />
            </button>
          </div>
        </div>

        <!-- Terminal View -->
        <div class="relative bg-slate-950 text-slate-100 rounded-xl p-4 font-mono text-xs max-h-[60vh] overflow-y-auto border border-slate-800 shadow-inner">
          <div v-if="loadingLogs" class="flex items-center gap-2 text-slate-400 py-6 justify-center">
            <Icon name="fluent:spinner-ios-20-filled" size="20" class="animate-spin text-primary" />
            <span>Fetching logs...</span>
          </div>
          <pre v-else class="whitespace-pre-wrap leading-relaxed font-mono select-text">{{ logContent || 'No logs available for this process.' }}</pre>
        </div>

        <div class="flex justify-end pt-2">
          <button @click="showLogsDialog = false" class="btn btn-sm btn-neutral">Close</button>
        </div>
      </div>
    </NativeDialog>
  </div>
</template>

<script setup>
useHead({ title: 'Process Manager (Oxmgr)' })

const oxmgrInstalled = ref(false);
const oxmgrVersion = ref('');
const loadingInstallCheck = ref(true);
const installingOxmgr = ref(false);
const loading = ref(false);
const processes = ref([]);

const showCreateDialog = ref(false);
const newProcess = ref({ name: '', script: '', args: [] });
const newProcessArgs = ref('');

const showLogsDialog = ref(false);
const activeLogProcessName = ref('');
const logContent = ref('');
const loadingLogs = ref(false);

onMounted(() => {
  checkOxmgrInstallation();
});

async function checkOxmgrInstallation() {
  loadingInstallCheck.value = true;
  try {
    const res = await useNuxtApp().$axiosApi.get('/oxmgr/installed');
    oxmgrInstalled.value = res.data.success;
    oxmgrVersion.value = res.data.version || '';

    if (oxmgrInstalled.value) {
      await loadProcesses();
    }
  } catch (err) {
    console.error('Error checking Oxmgr installation:', err);
    oxmgrInstalled.value = false;
  } finally {
    loadingInstallCheck.value = false;
  }
}

async function installOxmgr() {
  installingOxmgr.value = true;
  try {
    const res = await useNuxtApp().$axiosApi.post('/oxmgr/install');
    if (res.data.success) {
      useToaster('Oxmgr installed successfully!', 'bg-success text-success-content');
      await checkOxmgrInstallation();
    } else {
      useToaster(res.data.error || 'Failed to install Oxmgr', 'bg-error text-error-content');
    }
  } catch (err) {
    console.error('Error installing Oxmgr:', err);
    useToaster(errorText(err, 'Failed to install Oxmgr'), 'bg-error text-error-content');
  } finally {
    installingOxmgr.value = false;
  }
}

async function loadProcesses() {
  loading.value = true;
  try {
    const res = await useNuxtApp().$axiosApi.get('/oxmgr/list');
    processes.value = Array.isArray(res.data) ? res.data : [];
  } catch (err) {
    console.error('Error loading processes:', err);
    processes.value = [];
    useToaster(errorText(err, 'Failed to load processes'), 'bg-error text-error-content');
  } finally {
    loading.value = false;
  }
}

function errorText(err, fallback) {
  const data = err.data; // $axiosApi wraps ofetch, which puts the response body here
  return data?.output || data?.error || fallback;
}

function formatMemory(bytes) {
  return `${((bytes || 0) / 1024 / 1024).toFixed(1)} MB`;
}

function formatUptime(proc) {
  if (!isOnline(proc.status) || !proc.last_started_at) return 'N/A';
  const seconds = Math.max(0, Math.floor(Date.now() / 1000 - proc.last_started_at));
  const days = Math.floor(seconds / 86400);
  const hours = Math.floor((seconds % 86400) / 3600);
  const minutes = Math.floor((seconds % 3600) / 60);
  if (days) return `${days}d ${hours}h`;
  if (hours) return `${hours}h ${minutes}m`;
  return minutes ? `${minutes}m ${seconds % 60}s` : `${seconds}s`;
}

async function refreshProcesses() {
  await loadProcesses();
  useToaster('Oxmgr process list updated', 'bg-success text-success-content');
}

async function startAllProcesses() {
  loading.value = true;
  try {
    await useNuxtApp().$axiosApi.post('/oxmgr/start');
    useToaster('All processes started', 'bg-success text-success-content');
    await loadProcesses();
  } catch (err) {
    useToaster('Failed to start all processes', 'bg-error text-error-content');
  } finally {
    loading.value = false;
  }
}

async function stopAllProcesses() {
  loading.value = true;
  try {
    await useNuxtApp().$axiosApi.post('/oxmgr/stop');
    useToaster('All processes stopped', 'bg-warning text-warning-content');
    await loadProcesses();
  } catch (err) {
    useToaster('Failed to stop all processes', 'bg-error text-error-content');
  } finally {
    loading.value = false;
  }
}

async function restartAllProcesses() {
  loading.value = true;
  try {
    await useNuxtApp().$axiosApi.post('/oxmgr/restart');
    useToaster('All processes restarted', 'bg-info text-info-content');
    await loadProcesses();
  } catch (err) {
    useToaster('Failed to restart all processes', 'bg-error text-error-content');
  } finally {
    loading.value = false;
  }
}

async function startProcess(proc) {
  loading.value = true;
  try {
    await useNuxtApp().$axiosApi.post('/oxmgr/process/start', { name: proc.name });
    useToaster(`Process ${proc.name} started`, 'bg-success text-success-content');
    await loadProcesses();
  } catch (err) {
    useToaster(errorText(err, `Failed to start process ${proc.name}`), 'bg-error text-error-content');
  } finally {
    loading.value = false;
  }
}

async function stopProcess(proc) {
  loading.value = true;
  try {
    await useNuxtApp().$axiosApi.post('/oxmgr/process/stop', { name: proc.name });
    useToaster(`Process ${proc.name} stopped`, 'bg-warning text-warning-content');
    await loadProcesses();
  } catch (err) {
    useToaster(errorText(err, `Failed to stop process ${proc.name}`), 'bg-error text-error-content');
  } finally {
    loading.value = false;
  }
}

async function restartProcess(proc) {
  loading.value = true;
  try {
    await useNuxtApp().$axiosApi.post('/oxmgr/process/restart', { name: proc.name });
    useToaster(`Process ${proc.name} restarted`, 'bg-info text-info-content');
    await loadProcesses();
  } catch (err) {
    useToaster(errorText(err, `Failed to restart process ${proc.name}`), 'bg-error text-error-content');
  } finally {
    loading.value = false;
  }
}

async function deleteProcess(proc) {
  if (!confirm(`Are you sure you want to delete Oxmgr process "${proc.name}"?`)) {
    return;
  }
  loading.value = true;
  try {
    await useNuxtApp().$axiosApi.post('/oxmgr/process/delete', { name: proc.name });
    useToaster(`Process ${proc.name} deleted`, 'bg-neutral text-neutral-content');
    await loadProcesses();
  } catch (err) {
    useToaster(errorText(err, `Failed to delete process ${proc.name}`), 'bg-error text-error-content');
  } finally {
    loading.value = false;
  }
}

async function createProcess() {
  loading.value = true;
  try {
    const config = {
      name: newProcess.value.name,
      script: newProcess.value.script,
      args: newProcessArgs.value ? newProcessArgs.value.split(' ').filter(a => a.trim()) : []
    };
    await useNuxtApp().$axiosApi.post('/oxmgr/process/create', config);
    useToaster(`Process ${newProcess.value.name} created`, 'bg-success text-success-content');

    newProcess.value = { name: '', script: '', args: [] };
    newProcessArgs.value = '';
    showCreateDialog.value = false;

    await loadProcesses();
  } catch (err) {
    useToaster(errorText(err, `Failed to create process ${newProcess.value.name}`), 'bg-error text-error-content');
  } finally {
    loading.value = false;
  }
}

async function viewLogs(proc) {
  activeLogProcessName.value = proc.name;
  showLogsDialog.value = true;
  await fetchLogs(proc.name);
}

async function fetchLogs(name) {
  loadingLogs.value = true;
  try {
    const res = await useNuxtApp().$axiosApi.get(`/oxmgr/logs/${encodeURIComponent(name)}`);
    logContent.value = res.data.output || '';
  } catch (err) {
    logContent.value = 'Failed to load logs for this process.';
  } finally {
    loadingLogs.value = false;
  }
}

function copyLogs() {
  if (logContent.value) {
    navigator.clipboard.writeText(logContent.value);
    useToaster('Logs copied to clipboard', 'bg-success text-success-content');
  }
}

function isOnline(status) {
  return status === 'running';
}

function getStatusColor(status) {
  if (status === 'running') return 'bg-success';
  if (status === 'restarting' || status === 'scheduled') return 'bg-warning';
  if (status === 'crashed' || status === 'errored') return 'bg-error';
  return 'bg-neutral';
}

function getStatusTextColor(status) {
  if (status === 'running') return 'text-success';
  if (status === 'restarting' || status === 'scheduled') return 'text-warning';
  if (status === 'crashed' || status === 'errored') return 'text-error';
  return 'text-base-content';
}
</script>
