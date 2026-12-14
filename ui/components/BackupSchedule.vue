<template>
	<div class="bg-base-300 p-3 rounded text-sm">
		<div class="flex flex-wrap items-center justify-between gap-2">
			<div>
				<div class="font-medium">{{ saved?.enabled ? describeCron(saved.cron) : 'No scheduled backups' }}</div>
				<div v-if="saved?.enabled" class="text-xs text-base-content/60">
					Next: {{ formatDate(saved.next_run_at) }} · {{ describeRetention() }}
				</div>
			</div>
			<button v-if="saved && !form" @click="edit" class="btn btn-xs">{{ saved.enabled ? 'Change' : 'Set up' }}</button>
		</div>

		<form v-if="form" @submit.prevent="save(true)" class="space-y-4 pt-4">
			<div class="flex flex-wrap items-end gap-3">
				<label class="space-y-1">
					<span class="block text-xs font-semibold">Back up</span>
					<select v-model="form.frequency" class="select select-sm select-bordered">
						<option value="hourly">Every hour</option>
						<option value="daily">Every day</option>
						<option value="weekly">Every week</option>
						<option value="monthly">Every month</option>
						<option value="custom">Custom (cron)</option>
					</select>
				</label>
				<label v-if="form.frequency === 'weekly'" class="space-y-1">
					<span class="block text-xs font-semibold">On</span>
					<select v-model.number="form.weekday" class="select select-sm select-bordered">
						<option v-for="(name, i) in weekdays" :key="name" :value="i">{{ name }}</option>
					</select>
				</label>
				<label v-if="form.frequency === 'monthly'" class="space-y-1">
					<span class="block text-xs font-semibold">On day</span>
					<input v-model.number="form.day" type="number" min="1" max="28" required class="input input-sm input-bordered w-20" />
				</label>
				<label v-if="['daily', 'weekly', 'monthly'].includes(form.frequency)" class="space-y-1">
					<span class="block text-xs font-semibold">At</span>
					<input v-model="form.time" type="time" required class="input input-sm input-bordered w-36" />
				</label>
				<label v-if="form.frequency === 'custom'" class="space-y-1">
					<span class="block text-xs font-semibold">Minute, hour, day, month, weekday</span>
					<input v-model="form.cron" required class="input input-sm input-bordered font-mono" placeholder="0 3 * * *" />
				</label>
				<p class="text-xs text-base-content/60 pb-2">Server time, now {{ serverTime }}</p>
			</div>

			<label class="flex items-center gap-2 text-xs">
				<input type="checkbox" v-model="form.stop_app" class="checkbox checkbox-xs">
				Stop the app during the backup
			</label>

			<div v-for="place in places" :key="place.key" class="space-y-1">
				<div class="text-xs font-semibold">Keep {{ place.name }}</div>
				<div class="flex flex-wrap gap-3">
					<label v-for="rule in rules" :key="rule.key" class="flex items-center gap-2 text-xs">
						<input v-model.number="form[place.key][rule.key]" type="number" min="0" max="1000" required class="input input-xs input-bordered w-16" />
						{{ rule.label }}
					</label>
				</div>
			</div>
			<p class="text-xs text-base-content/60">
				A backup is deleted when none of these numbers covers it any more. "Daily" keeps the last backup of a day, and so on.
				Backups you make yourself are never deleted automatically.
			</p>

			<p v-if="error" class="text-xs text-error whitespace-pre-wrap">{{ error }}</p>
			<div class="flex flex-wrap gap-2">
				<button type="submit" :disabled="saving" class="btn btn-sm btn-primary">Save</button>
				<button type="button" @click="form = null" class="btn btn-sm btn-ghost">Cancel</button>
				<button v-if="saved.enabled" type="button" @click="save(false)" :disabled="saving" class="btn btn-sm btn-ghost text-error">Turn off</button>
			</div>
		</form>
	</div>
</template>

<script setup>
const props = defineProps({
	appId: { type: [String, Number], required: true },
})

const { $axiosApi } = useNuxtApp()
const snackbar = useSnackbar()
const url = `/applications/${props.appId}/backup-schedule`

const saved = ref(null)
const storage = ref({ local: true, s3: false })
const serverTime = ref('')
const form = ref(null)
const saving = ref(false)
const error = ref('')

const rules = [
	{ key: 'last', label: 'latest' },
	{ key: 'daily', label: 'daily' },
	{ key: 'weekly', label: 'weekly' },
	{ key: 'monthly', label: 'monthly' },
]
const places = computed(() => [
	storage.value.local && { key: 'keep_local', name: 'on this server' },
	storage.value.s3 && { key: 'keep_remote', name: 'on S3' },
].filter(Boolean))

const formatDate = (date) => date ? new Date(date).toLocaleString() : ''

const describeRetention = () => places.value.map(place => {
	const counts = rules.filter(rule => saved.value[place.key][rule.key]).map(rule => `${saved.value[place.key][rule.key]} ${rule.label}`)
	return `keeps ${counts.join(', ')} ${place.name}`
}).join(' · ')

const apply = (response) => {
	saved.value = response.data.data
	storage.value = { local: response.data.local, s3: response.data.s3 }
	serverTime.value = response.data.server_time.slice(11, 16)
}

const load = async () => {
	try {
		apply(await $axiosApi.get(url))
	} catch (e) {
		snackbar.add({ type: 'error', text: $axiosApi.getError(e).error })
	}
}

const edit = async () => {
	await load() // the storage settings and the time may have changed
	error.value = ''
	form.value = { ...parseCron(saved.value.cron), ...JSON.parse(JSON.stringify(saved.value)) }
}

const save = async (enabled) => {
	saving.value = true
	error.value = ''
	try {
		const { stop_app, keep_local, keep_remote } = form.value
		apply(await $axiosApi.put(url, { enabled, cron: enabled ? buildCron(form.value) : saved.value.cron, stop_app, keep_local, keep_remote }))
		form.value = null
	} catch (e) {
		error.value = $axiosApi.getError(e).error
	} finally {
		saving.value = false
	}
}

onMounted(load)
defineExpose({ reload: load })
</script>
