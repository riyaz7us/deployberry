<template>
  <div class="bg-base-200 rounded-lg p-4 border border-base-300">
    <!-- Header -->
    <div class="flex items-center mb-3">
      <Icon
        :name="webserver?.active_server === 'nginx' || webserver?.nginx ? 'skill-icons:nginx' : webserver?.active_server === 'caddy' || webserver?.caddy ? 'mdi:web-plus' : 'mdi:server'"
        class="w-6 h-6 mr-3 flex-shrink-0" :class="webserver?.available ? 'text-success' : 'text-base-content/40'" />
      <div class="flex-1 min-w-0">
        <h3 class="font-medium text-base-content truncate">Web Server</h3>
        <p class="text-sm" :class="webserver?.available ? 'text-success' : 'text-error'">
          {{ webserver?.available ? `Available (${activeServerName})` : 'Not Installed' }}
        </p>
      </div>
      <div class="flex items-center gap-2">
        <div :class="webserver?.available ? 'badge badge-success badge-sm' : 'badge badge-error badge-sm'">
          {{ webserver?.available ? 'Available' : 'Required' }}
        </div>
      </div>
    </div>

    <!-- Description -->
    <div class="text-xs text-base-content/60 mb-3">
      <div v-if="webserver?.available">
        Web server ({{ activeServerName }}) is ready to route traffic.
      </div>
      <div v-else>
        A web server (Nginx or Caddy) is required to serve applications.
      </div>
    </div>

    <!-- Install Buttons (Only shown when neither is available) -->
    <div v-if="!webserver?.available" class="flex flex-wrap gap-2 pt-1">
      <button @click="installWebserver('nginx')" :disabled="installing" class="btn btn-sm btn-primary flex-1">
        <Icon v-if="installing && targetServer === 'nginx'" name="mdi:loading" class="animate-spin mr-1" />
        <Icon v-else name="mdi:download" class="mr-1" />
        Nginx
      </button>

      <button @click="installWebserver('caddy')" :disabled="installing" class="btn btn-sm btn-secondary flex-1">
        <Icon v-if="installing && targetServer === 'caddy'" name="mdi:loading" class="animate-spin mr-1" />
        <Icon v-else name="mdi:download" class="mr-1" />
        Caddy
      </button>
    </div>

    <NativeExecutionResultModal v-model="executionResult" title="Web Server Installation" />
  </div>
</template>

<script setup>
import { ref, computed } from 'vue'

const props = defineProps({
  webserver: {
    type: Object,
    default: () => ({ available: false, active_server: '', nginx: false, caddy: false })
  }
})

const emit = defineEmits(['installed'])

const installing = ref(false)
const targetServer = ref('')
const executionResult = ref(null)

const activeServerName = computed(() => {
  if (props.webserver?.active_server === 'caddy' || (!props.webserver?.nginx && props.webserver?.caddy)) {
    return 'Caddy'
  }
  if (props.webserver?.active_server === 'nginx' || props.webserver?.nginx) {
    return 'Nginx'
  }
  return 'None'
})

const installWebserver = async (server) => {
  installing.value = true
  targetServer.value = server

  try {
    const response = await useNuxtApp().$axiosApi.post(`/${server}/install`)

    if (!response.data.success) {
      const errData = response.data || {}
      executionResult.value = {
        success: false,
        message: errData.message || `Failed to install ${server}`,
        error: errData.error || errData.message,
        steps: errData.steps || []
      }
      return
    }

    if (response.data.steps && response.data.steps.length > 0) {
      executionResult.value = {
        success: true,
        message: `${server.toUpperCase()} installed successfully`,
        steps: response.data.steps
      }
    } else {
      useToaster(`${server.toUpperCase()} installed successfully`, "bg-green-500 text-white")
    }

    emit('installed', { type: 'webserver', name: server })
  } catch (error) {
    const errRes = useNuxtApp().$axiosApi.getError(error)
    executionResult.value = {
      success: false,
      message: errRes.message || `Failed to install ${server}`,
      error: errRes.error,
      steps: errRes.steps.length ? errRes.steps : (errRes.error ? [{ Name: "Installation", Error: errRes.error }] : [])
    }
    useToaster(errRes.message || `Failed to install ${server}`, "bg-red-500 text-white")
  } finally {
    installing.value = false
    targetServer.value = ''
  }
}
</script>
