<template>
  <div class="px-4 py-3 sm:px-6 sm:py-4 space-y-6">
    <!-- Page Header -->
    <div class="flex flex-col sm:flex-row sm:items-center justify-between gap-4">
      <div class="space-y-1">
        <h1 class="text-2xl font-bold text-base-content flex items-center gap-3">
          <Icon name="mdi:wall-fire" size="32" class="text-error" />
          Firewall Manager
        </h1>
        <p class="text-sm text-base-content/60">
          Manage system-wide network rules, inbound/outbound chains, and open/closed ports
        </p>
      </div>

      <div class="flex items-center gap-2">
        <button @click="loadAll" :disabled="loading" class="btn btn-ghost btn-sm gap-2">
          <Icon name="mdi:refresh" :class="{ 'animate-spin': loading }" size="18" />
          Refresh
        </button>
      </div>
    </div>

    <!-- Status & Engine Overview Card -->
    <div class="card bg-base-100 card-bordered p-5 space-y-4 shadow-sm">
      <div class="flex flex-col sm:flex-row items-start sm:items-center justify-between gap-4">
        <div class="flex items-center gap-4">
          <div :class="['w-4 h-4 rounded-full animate-pulse', status.active ? 'bg-success' : 'bg-error']"></div>
          <div>
            <div class="flex items-center gap-2">
              <span class="text-lg font-semibold">
                {{ status.active ? 'Firewall Active' : 'Firewall Inactive' }}
              </span>
              <span class="badge badge-primary badge-outline font-mono text-xs uppercase">
                Engine: {{ status.engine || 'Detecting...' }}
              </span>
            </div>
            <p class="text-xs text-base-content/60 mt-0.5">
              {{ status.rules_count || 0 }} total rule(s) active on system
            </p>
            <p class="text-[11px] text-info flex items-center gap-1 mt-1">
              <Icon name="mdi:shield-check" size="14" />
              <span>Port 7717 (Control Panel) is auto-allowed to prevent lockout</span>
            </p>
          </div>
        </div>

        <div class="flex items-center gap-2">
          <button v-if="!status.active" @click="openEnableModal" :disabled="actionLoading"
            class="btn btn-success btn-sm gap-2">
            <Icon v-if="actionLoading" name="mdi:loading" size="16" class="animate-spin" />
            <Icon v-else name="mdi:power" size="16" />
            Enable Firewall
          </button>
          <button v-else @click="toggleFirewall(false)" :disabled="actionLoading" class="btn btn-error btn-sm gap-2">
            <Icon v-if="actionLoading" name="mdi:loading" size="16" class="animate-spin" />
            <Icon v-else name="mdi:power-off" size="16" />
            Disable Firewall
          </button>
        </div>
      </div>
    </div>

    <!-- Quick Port Presets -->
    <div class="card bg-base-100 card-bordered p-4 space-y-3 shadow-sm">
      <h2 class="text-xs font-semibold uppercase tracking-wider text-base-content/60 flex items-center gap-2">
        <Icon name="mdi:lightning-bolt" size="16" class="text-warning" />
        Quick Allow Presets
      </h2>
      <div class="flex flex-wrap gap-2">
        <button v-for="preset in presets" :key="preset.name" @click="applyPreset(preset)"
          class="btn btn-xs btn-outline hover:btn-primary gap-1.5 transition-all">
          <Icon :name="preset.icon" size="14" />
          {{ preset.name }} ({{ preset.port }})
        </button>
      </div>
    </div>

    <!-- Add Rule Card (Horizontal Multi-Column Layout) -->
    <div class="card bg-base-100 card-bordered p-5 space-y-3 shadow-sm">
      <div class="flex items-center justify-between">
        <h2 class="text-base font-semibold flex items-center gap-2">
          <Icon name="mdi:plus-circle" size="20" class="text-primary" />
          Add Firewall Rule
        </h2>
        <span class="text-xs text-base-content/50">
          Source IP defaults to <code class="bg-base-200 px-1 rounded text-[11px]">Anywhere (0.0.0.0/0)</code> if left blank
        </span>
      </div>

      <form @submit.prevent="submitRule" class="grid grid-cols-1 sm:grid-cols-2 md:grid-cols-3 lg:grid-cols-6 gap-3 items-end">
        <!-- Port -->
        <div class="form-control">
          <label class="label py-1"><span class="label-text text-xs font-medium">Port / Range *</span></label>
          <input v-model="newRule.port" type="text" placeholder="e.g. 80, 443"
            class="input input-sm input-bordered w-full" required />
        </div>

        <!-- Protocol -->
        <div class="form-control">
          <label class="label py-1"><span class="label-text text-xs font-medium">Protocol</span></label>
          <select v-model="newRule.protocol" class="select select-sm select-bordered w-full">
            <option value="tcp">TCP</option>
            <option value="udp">UDP</option>
            <option value="any">ANY (TCP/UDP)</option>
          </select>
        </div>

        <!-- Direction -->
        <div class="form-control">
          <label class="label py-1"><span class="label-text text-xs font-medium">Direction</span></label>
          <select v-model="newRule.direction" class="select select-sm select-bordered w-full">
            <option value="in">IN (Inbound)</option>
            <option value="out">OUT (Outbound)</option>
          </select>
        </div>

        <!-- Action -->
        <div class="form-control">
          <label class="label py-1"><span class="label-text text-xs font-medium">Action</span></label>
          <select v-model="newRule.action" class="select select-sm select-bordered w-full">
            <option value="allow">ALLOW (Accept)</option>
            <option value="deny">DENY (Block)</option>
          </select>
        </div>

        <!-- Source IP -->
        <div class="form-control">
          <label class="label py-1">
            <span class="label-text text-xs font-medium">Source IP (Optional)</span>
          </label>
          <input v-model="newRule.source" type="text" placeholder="Anywhere (Default)"
            class="input input-sm input-bordered w-full" />
        </div>

        <!-- Comment & Submit Button -->
        <div class="form-control">
          <label class="label py-1"><span class="label-text text-xs font-medium">Label / Note</span></label>
          <div class="flex gap-2">
            <input v-model="newRule.comment" type="text" placeholder="e.g. Web App"
              class="input input-sm input-bordered w-full" />
            <button type="submit" :disabled="addLoading" class="btn btn-primary btn-sm gap-1 px-4">
              <Icon v-if="addLoading" name="mdi:loading" size="16" class="animate-spin" />
              <Icon v-else name="mdi:plus" size="16" />
              Add
            </button>
          </div>
        </div>
      </form>
    </div>

    <!-- Active Rules Table (Full Width) -->
    <div class="card bg-base-100 card-bordered p-5 space-y-4 shadow-sm">
      <div class="flex flex-col sm:flex-row items-start sm:items-center justify-between gap-3">
        <h2 class="text-base font-semibold flex items-center gap-2">
          <Icon name="mdi:format-list-bulleted" size="20" />
          Active Rules
        </h2>

        <!-- Filter Tabs -->
        <div class="tabs tabs-boxed bg-base-200 p-1">
          <button @click="filterDir = 'all'" :class="['tab tab-xs', filterDir === 'all' ? 'tab-active' : '']">
            All ({{ rules.length }})
          </button>
          <button @click="filterDir = 'in'" :class="['tab tab-xs', filterDir === 'in' ? 'tab-active' : '']">
            Inbound ({{ inCount }})
          </button>
          <button @click="filterDir = 'out'" :class="['tab tab-xs', filterDir === 'out' ? 'tab-active' : '']">
            Outbound ({{ outCount }})
          </button>
        </div>
      </div>

      <!-- Table -->
      <div class="overflow-x-auto">
        <table class="table table-sm w-full">
          <thead>
            <tr class="bg-base-200/50 text-xs">
              <th>ID</th>
              <th>Direction</th>
              <th>Action</th>
              <th>Port / Protocol</th>
              <th>Source</th>
              <th>Comment</th>
              <th class="text-right">Action</th>
            </tr>
          </thead>
          <tbody>
            <tr v-if="filteredRules.length === 0">
              <td colspan="7" class="text-center py-8 text-base-content/50 text-sm">
                <div class="flex flex-col items-center gap-2">
                  <Icon name="mdi:shield-outline" size="32" class="opacity-40" />
                  <span>No firewall rules found</span>
                </div>
              </td>
            </tr>
            <tr v-for="r in filteredRules" :key="r.id || (r.port + r.direction + r.protocol)" class="hover">
              <td class="font-mono text-xs text-base-content/60">#{{ r.id || '-' }}</td>
              <td>
                <span v-if="r.direction === 'in'" class="badge badge-info badge-sm font-semibold text-[10px]">
                  IN
                </span>
                <span v-else class="badge badge-secondary badge-sm font-semibold text-[10px]">
                  OUT
                </span>
              </td>
              <td>
                <span v-if="r.action === 'allow'" class="badge badge-success badge-sm font-semibold text-[10px]">
                  ALLOW
                </span>
                <span v-else class="badge badge-error badge-sm font-semibold text-[10px]">
                  DENY
                </span>
              </td>
              <td class="font-medium text-sm">
                {{ r.port }}
                <span class="text-xs font-mono text-base-content/60 uppercase">/{{ r.protocol || 'any' }}</span>
              </td>
              <td class="text-xs font-mono text-base-content/70">
                {{ r.source || 'Anywhere' }}
              </td>
              <td class="text-xs text-base-content/70 max-w-[150px] truncate">
                {{ r.comment || '-' }}
              </td>
              <td class="text-right">
                <button @click="confirmDeleteRule(r)" :disabled="deleteLoadingId === r.id"
                  class="btn btn-ghost btn-xs text-error hover:bg-error/10">
                  <Icon v-if="deleteLoadingId === r.id" name="mdi:loading" size="14" class="animate-spin" />
                  <Icon v-else name="mdi:trash-can-outline" size="14" />
                </button>
              </td>
            </tr>
          </tbody>
        </table>
      </div>
    </div>

    <!-- Enable Firewall Modal Dialog using NativeDialog -->
    <NativeDialog v-model="showEnableModal">
      <div v-if="showEnableModal" class="space-y-4 min-w-[320px] max-w-lg">
        <h3 class="font-bold text-lg flex items-center gap-2 text-base-content">
          <Icon name="mdi:shield-outline" size="24" class="text-primary" />
          Enable System Firewall
        </h3>
        <p class="text-xs text-base-content/70">
          Enabling the firewall will block incoming connections by default. Select ports to allow upon activation:
        </p>

        <div class="space-y-2 bg-base-200/50 p-3 rounded-lg border border-base-300">
          <!-- Port 7717 - Fixed Required Control Panel Port -->
          <label class="flex items-center justify-between p-2 rounded bg-base-200/80 cursor-not-allowed">
            <div class="flex items-center gap-3">
              <input type="checkbox" checked disabled class="checkbox checkbox-primary checkbox-sm" />
              <div>
                <span class="font-semibold text-sm">Port 7717</span>
                <span class="text-xs text-base-content/60 ml-2">(Deployberry Control Panel)</span>
              </div>
            </div>
            <span class="badge badge-success badge-sm font-semibold text-[10px]">Allowed</span>
          </label>

          <!-- Customizable initial ports -->
          <label v-for="p in initialPortOptions" :key="p.port" class="flex items-center justify-between p-2 rounded hover:bg-base-200 cursor-pointer">
            <div class="flex items-center gap-3">
              <input type="checkbox" v-model="selectedPorts" :value="p.port" class="checkbox checkbox-primary checkbox-sm" />
              <div>
                <span class="font-semibold text-sm">Port {{ p.port }}</span>
                <span class="text-xs text-base-content/60 ml-2">({{ p.label }})</span>
              </div>
            </div>
          </label>
        </div>

        <div class="flex justify-end gap-2 pt-2">
          <button @click="showEnableModal = false" class="btn btn-ghost btn-sm">Cancel</button>
          <button @click="confirmEnableFirewall" :disabled="actionLoading" class="btn btn-success btn-sm gap-2">
            <Icon v-if="actionLoading" name="mdi:loading" size="16" class="animate-spin" />
            <Icon v-else name="mdi:power" size="16" />
            Enable Firewall
          </button>
        </div>
      </div>
    </NativeDialog>
  </div>
</template>

<script setup>
import { ref, computed, onMounted } from 'vue'

useHead({ title: 'Firewall Manager' })

const snackbar = useSnackbar()

const loading = ref(false)
const actionLoading = ref(false)
const addLoading = ref(false)
const deleteLoadingId = ref(null)

const showEnableModal = ref(false)
const selectedPorts = ref(['22', '80', '443'])

const initialPortOptions = [
  { port: '22', label: 'SSH Access' },
  { port: '80', label: 'HTTP Web Traffic' },
  { port: '443', label: 'HTTPS Web Traffic' }
]

const status = ref({
  active: false,
  engine: '',
  rules_count: 0
})

const rules = ref([])
const filterDir = ref('all')

const newRule = ref({
  port: '',
  direction: 'in',
  action: 'allow',
  protocol: 'tcp',
  source: '',
  comment: ''
})

const presets = [
  { name: 'HTTP', port: '80', icon: 'mdi:web' },
  { name: 'HTTPS', port: '443', icon: 'mdi:lock' },
  { name: 'SSH', port: '22', icon: 'mdi:console' },
  { name: 'MySQL', port: '3306', icon: 'mdi:database' },
  { name: 'PostgreSQL', port: '5432', icon: 'mdi:database-search' },
  { name: 'Redis', port: '6379', icon: 'mdi:cube-outline' },
  { name: 'Node.js', port: '3000', icon: 'skill-icons:nodejs-dark' }
]

const inCount = computed(() => rules.value.filter(r => r.direction === 'in').length)
const outCount = computed(() => rules.value.filter(r => r.direction === 'out').length)

const filteredRules = computed(() => {
  if (filterDir.value === 'all') return rules.value
  return rules.value.filter(r => r.direction === filterDir.value)
})

const loadStatus = () => {
  useNuxtApp().$axiosApi.get('/firewall/status')
    .then((res) => {
      if (res.data.success) {
        status.value = res.data
      }
    })
    .catch((err) => {
      console.error('Error fetching firewall status:', err)
    })
}

const loadRules = () => {
  loading.value = true
  useNuxtApp().$axiosApi.get('/firewall/rules')
    .then((res) => {
      if (res.data.success) {
        rules.value = res.data.rules || []
      }
    })
    .catch((err) => {
      console.error('Error loading firewall rules:', err)
    })
    .finally(() => {
      loading.value = false
    })
}

const loadAll = () => {
  loadStatus()
  loadRules()
}

const openEnableModal = () => {
  selectedPorts.value = ['22', '80', '443']
  showEnableModal.value = true
}

const confirmEnableFirewall = () => {
  actionLoading.value = true
  const portsToEnable = Array.from(new Set(['7717', ...selectedPorts.value]))
  useNuxtApp().$axiosApi.post('/firewall/enable', { ports: portsToEnable })
    .then((res) => {
      if (res.data.success) {
        snackbar.add({ type: 'success', text: 'Firewall enabled successfully' })
        showEnableModal.value = false
        loadAll()
      }
    })
    .catch((err) => {
      const errRes = useNuxtApp().$axiosApi.getError(err)
      snackbar.add({ type: 'error', text: errRes.message || 'Failed to enable firewall' })
    })
    .finally(() => {
      actionLoading.value = false
    })
}

const toggleFirewall = (enable) => {
  if (enable) {
    openEnableModal()
    return
  }

  actionLoading.value = true
  useNuxtApp().$axiosApi.post('/firewall/disable')
    .then((res) => {
      if (res.data.success) {
        snackbar.add({ type: 'success', text: 'Firewall disabled' })
        loadAll()
      }
    })
    .catch((err) => {
      const errRes = useNuxtApp().$axiosApi.getError(err)
      snackbar.add({ type: 'error', text: errRes.message || 'Failed to disable firewall' })
    })
    .finally(() => {
      actionLoading.value = false
    })
}

const applyPreset = (preset) => {
  newRule.value.port = preset.port
  newRule.value.protocol = 'tcp'
  newRule.value.direction = 'in'
  newRule.value.action = 'allow'
  newRule.value.comment = `Allow ${preset.name}`
}

const resetForm = () => {
  newRule.value = {
    port: '',
    direction: 'in',
    action: 'allow',
    protocol: 'tcp',
    source: '',
    comment: ''
  }
}

const submitRule = () => {
  if (!newRule.value.port) return
  addLoading.value = true
  useNuxtApp().$axiosApi.post('/firewall/rule/add', newRule.value)
    .then((res) => {
      if (res.data.success) {
        snackbar.add({ type: 'success', text: `Rule for port ${newRule.value.port} added` })
        resetForm()
        loadAll()
      }
    })
    .catch((err) => {
      const errRes = useNuxtApp().$axiosApi.getError(err)
      snackbar.add({ type: 'error', text: errRes.message || 'Failed to add firewall rule' })
    })
    .finally(() => {
      addLoading.value = false
    })
}

const confirmDeleteRule = (rule) => {
  if (!confirm(`Are you sure you want to delete rule for port ${rule.port}?`)) return
  deleteRule(rule)
}

const deleteRule = (rule) => {
  deleteLoadingId.value = rule.id
  useNuxtApp().$axiosApi.post('/firewall/rule/delete', rule)
    .then((res) => {
      if (res.data.success) {
        snackbar.add({ type: 'success', text: `Rule #${rule.id || rule.port} deleted` })
        loadAll()
      }
    })
    .catch((err) => {
      const errRes = useNuxtApp().$axiosApi.getError(err)
      snackbar.add({ type: 'error', text: errRes.message || 'Failed to delete rule' })
    })
    .finally(() => {
      deleteLoadingId.value = null
    })
}

onMounted(() => {
  loadAll()
})
</script>
