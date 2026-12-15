<template>
  <NativeDialog v-model="isOpen">
    <div class="card bg-base-100 shadow-xl border border-base-300 p-6 max-w-2xl w-full mx-4">
      <div class="card-body p-0 sm:p-2">
        <div class="flex items-center justify-between border-b border-base-300 pb-3 mb-4">
          <h3 class="card-title text-lg font-bold flex items-center gap-2">
            <Icon :name="status?.success ? 'mdi:check-circle' : 'mdi:alert-circle'"
              :class="status?.success ? 'text-success' : 'text-error'" size="24" />
            {{ title || (status?.success ? 'Operation Successful' : 'Operation Failed') }}
          </h3>
        </div>

        <div
          :class="status?.success ? 'alert alert-success border border-success/30 text-success-content p-3 rounded-lg mb-4' : 'alert alert-error/10 border border-error/30 text-error p-3 rounded-lg mb-4'">
          <div>
            <p class="text-sm font-medium" v-if="status">
              <span v-if="status.message">{{ status.message }}</span>
              <span v-else-if="status.error">{{ status.error }}</span>
              <span v-else-if="status.success">
                "Completed Successfully"
              </span>
              <span v-else>An Error Occured During Execution</span>
            </p>
            <p v-if="status?.error && status?.message && status.error !== status.message"
              class="text-xs mt-1 font-mono opacity-90 whitespace-pre-wrap break-words">{{ status.error }}</p>
          </div>
        </div>

        <!-- Execution Steps list -->
        <div v-if="steps && steps.length" class="mt-2 space-y-2">
          <h4 class="text-xs font-semibold text-base-content/80 uppercase tracking-wider">Execution Steps:</h4>
          <div class="space-y-3 max-h-80 overflow-y-auto pr-1">
            <div v-for="(step, index) in steps" :key="index" class="border border-base-300 rounded-lg p-3 bg-base-200">
              <div class="flex items-start justify-between mb-2">
                <div class="flex items-center gap-2">
                  <span class="badge badge-primary badge-sm">{{ step.Index !== undefined ? step.Index + 1 : index + 1
                  }}</span>
                  <h5 class="font-semibold text-sm text-base-content">{{ step.Name || step.name || step.Label ||
                    step.label || ('Step ' + (index + 1)) }}</h5>
                </div>
                <div class="flex items-center">
                  <Icon v-if="step.Error || step.error" name="mdi:alert-circle" class="w-5 h-5 text-error" />
                  <Icon v-else-if="step.Output || step.output" name="mdi:check-circle" class="w-5 h-5 text-success" />
                  <Icon v-else name="mdi:check-circle-outline" class="w-5 h-5 text-success/70" />
                </div>
              </div>

              <!-- Output -->
              <div v-if="step.Output || step.output" class="mt-2">
                <div class="text-[11px] font-semibold text-base-content/70 mb-1">Output:</div>
                <pre
                  class="bg-base-100 border border-base-300 rounded p-2 text-xs font-mono text-base-content/90 whitespace-pre-wrap max-h-48 overflow-y-auto">{{ step.Output || step.output }}</pre>
              </div>

              <!-- Error -->
              <div v-if="step.Error || step.error" class="mt-2">
                <div class="text-[11px] font-semibold text-error/80 mb-1">Error Details:</div>
                <pre
                  class="bg-error/10 border border-error/20 rounded p-2 text-xs font-mono text-error whitespace-pre-wrap max-h-48 overflow-y-auto">{{ step.Error || step.error }}</pre>
              </div>
            </div>
          </div>
        </div>

        <div class="card-actions justify-end mt-6 border-t border-base-300 pt-3">
          <button @click="close" class="btn btn-sm btn-neutral">Close</button>
        </div>
      </div>
    </div>
  </NativeDialog>
</template>

<script setup>
import { computed } from 'vue'

const props = defineProps({
  modelValue: {
    type: [Object, Boolean],
    default: null
  },
  title: {
    type: String,
    default: ''
  }
})

const emit = defineEmits(['update:modelValue'])

const isOpen = computed({
  get: () => !!props.modelValue,
  set: (val) => {
    if (!val) {
      emit('update:modelValue', null)
    }
  }
})

const status = computed(() => {
  if (typeof props.modelValue === 'object' && props.modelValue !== null) {
    return props.modelValue
  }
  return null
})

const steps = computed(() => {
  return status.value?.steps || []
})

const close = () => {
  emit('update:modelValue', null)
}
</script>
