<template>
	<div class="px-4 py-3 sm:px-6 sm:py-4 space-y-6 sm:space-y-8">
		<!-- Loading State -->
		<div v-if="loading" class="text-center py-12">
			<Icon name="mdi:loading" size="32" class="animate-spin text-base-content/60 mx-auto mb-4" />
			<p class="text-base-content/60">Loading application details...</p>
		</div>

		<!-- Application Details -->
		<div v-else-if="application" class="space-y-6">
			<!-- Header -->
			<div class="flex flex-col sm:flex-row sm:items-center justify-between gap-4">
				<div class="flex items-center gap-4 min-w-0">
					<Icon :name="getAppIcon(application.provider)" size="40" class="text-base-content/70 flex-shrink-0" />
					<div class="min-w-0">
						<h1 class="text-2xl font-bold text-base-content truncate">{{ application.display_name }}</h1>
						<p class="text-base-content/60 truncate">{{ application.description }}</p>
					</div>
				</div>
				<div class="flex items-center gap-2 w-full sm:w-auto justify-between sm:justify-end border-t border-base-300/30 pt-3 sm:pt-0 sm:border-t-0">
					<span 
							:class="getStatusClass(application.status)"
							class="px-3 py-1 text-sm rounded-full capitalize font-medium"
					>
						{{ application.status }}
					</span>
					<a 
							v-if="application.domain"
							:href="`//${application.domain}`" 
							target="_blank" 
							class="px-3 py-1 text-sm btn btn-success rounded flex items-center gap-1 text-xs"
					>
						<Icon name="mdi:open-in-new" size="16" />
						Visit Site
					</a>
				</div>
			</div>

			<!-- Quick Actions -->
			<div class="flex flex-wrap gap-2">
				<button 
						@click="toggleAppStatus()"
						:disabled="statusLoading"
						:class="isAppActive(application.status) ? 'btn-warning' : 'btn-primary'"
						class="px-4 py-2 rounded flex items-center gap-2 disabled:opacity-50"
				>
					<Icon 
							:name="statusLoading ? 'mdi:loading' : (isAppActive(application.status) ? 'mdi:stop' : 'mdi:play')" 
							:size="16" 
							:class="statusLoading ? 'animate-spin' : ''" 
					/>
					{{ isAppActive(application.status) ? 'Stop' : 'Start' }}
				</button>
				
				<button 
						@click="restartApp()"
						:disabled="statusLoading"
						class="px-4 py-2 btn btn-secondary rounded flex items-center gap-2 disabled:opacity-50"
				>
					<Icon name="mdi:restart" size="16" />
					Restart
				</button>
				
				<button 
						@click="updateApp()"
						:disabled="updateLoading"
						class="px-4 py-2 btn btn-info rounded flex items-center gap-2 disabled:opacity-50"
				>
					<Icon 
							:name="updateLoading ? 'mdi:loading' : 'mdi:package-up'" 
							:size="16" 
							:class="updateLoading ? 'animate-spin' : ''" 
					/>
					Update
				</button>

				<button 
						v-if="application.domain"
						@click="republishWebConfig()"
						:disabled="webConfigLoading"
						class="px-4 py-2 btn btn-outline btn-secondary rounded flex items-center gap-2 disabled:opacity-50"
						title="Republish and reload web server configuration (Caddy)"
				>
					<Icon 
							:name="webConfigLoading ? 'mdi:loading' : 'mdi:web-sync'" 
							:size="16" 
							:class="webConfigLoading ? 'animate-spin' : ''" 
					/>
					Republish Web Config
				</button>
				
				<button 
						@click="showDeleteDialog = true"
						class="px-4 py-2 btn btn-error rounded flex items-center gap-2"
				>
					<Icon name="mdi:delete" size="16" />
					Delete
				</button>
			</div>

			<!-- Application Info Grid -->
			<div class="grid grid-cols-1 md:grid-cols-2 lg:grid-cols-3 gap-6">
				<!-- Basic Info -->
				<div class="card p-4 bg-base-200">
					<h3 class="font-semibold text-base-content mb-3">Basic Information</h3>
					<div class="space-y-2 text-sm">
						<div class="flex justify-between">
							<span class="text-base-content/60">Provider:</span>
							<span class="text-base-content/80 capitalize">{{ application.provider }}</span>
						</div>
						<div class="flex justify-between">
							<span class="text-base-content/60">Version:</span>
							<span class="text-base-content/80">{{ application.version }}</span>
						</div>
						<div class="flex justify-between">
							<span class="text-base-content/60">Status:</span>
							<span :class="getStatusClass(application.status)" class="px-2 py-1 text-xs rounded-full capitalize">
								{{ application.status }}
							</span>
						</div>
						<div class="flex justify-between">
							<span class="text-base-content/60">Deploy Method:</span>
							<span class="text-base-content/80 capitalize">{{ application.deploy_method }}</span>
						</div>
					</div>
				</div>

				<!-- Technical Stack -->
				<div class="card p-4 bg-base-200">
					<h3 class="font-semibold text-base-content mb-3">Technical Stack</h3>
					<div class="space-y-2 text-sm">
						<div class="flex justify-between">
							<span class="text-base-content/60">Runtime:</span>
							<span class="text-base-content/80">{{ application.runtime }}</span>
						</div>
						<div class="flex justify-between">
							<span class="text-base-content/60">Web Server:</span>
							<span class="text-base-content/80">{{ application.webserver }}</span>
						</div>
						<div class="flex justify-between">
							<span class="text-base-content/60">Process Manager:</span>
							<span class="text-base-content/80">{{ application.process_manager }}</span>
						</div>
					</div>
				</div>

				<!-- Path & Domain -->
				<div class="card p-4 bg-base-200">
					<h3 class="font-semibold text-base-content mb-3">Location & Ingress</h3>
					<div class="space-y-2 text-sm">
						<div>
							<span class="text-base-content/60 block mb-1">Ingress Endpoint:</span>
							<p class="text-base-content/80 font-mono bg-base-300 p-2 rounded">
								{{ application.domain || 'Direct TCP/IP Service' }}
							</p>
						</div>
						<div>
							<span class="text-base-content/60 block mb-1">Path:</span>
							<p class="text-base-content/80 font-mono text-xs bg-base-300 p-2 rounded">
								{{ application.path }}
							</p>
						</div>
					</div>
				</div>
			</div>

			<!-- Application Commands -->
			<div v-if="commands && Object.keys(commands).length" class="card p-4 bg-base-200">
				<h3 class="font-semibold text-base-content mb-4">Application Commands</h3>
				<div class="grid grid-cols-1 md:grid-cols-2 lg:grid-cols-3 gap-4">
					<div 
							v-for="(cmd, key) in commands" 
							:key="key"
							@click="executeCommand(key, cmd)"
							class="p-3 border border-base-300 rounded hover:bg-base-300 cursor-pointer transition-colors"
					>
						<div class="flex items-center gap-2 mb-2">
							<Icon :name="getCommandIcon(key)" size="20" class="text-primary-500" />
							<h4 class="font-medium text-base-content">{{ cmd.label }}</h4>
						</div>
						<p class="text-xs text-base-content/60">{{ cmd.help }}</p>
					</div>
				</div>
			</div>

			<!-- Backups -->
			<div v-if="application.runtime === 'docker'" class="card p-4 bg-base-200 space-y-3">
				<div class="flex flex-wrap items-center justify-between gap-3">
					<h3 class="font-semibold text-base-content">Backups</h3>
					<div class="flex flex-wrap items-center gap-4">
						<label class="flex items-center gap-2 text-xs"
								title="Databases such as MySQL, MariaDB and PostgreSQL are always consistent. Use this for apps that keep other data in use, such as SQLite.">
							<input type="checkbox" v-model="stopForBackup" class="checkbox checkbox-xs">
							Stop the app during the backup
						</label>
						<button @click="startBackup()" :disabled="backupRunning" class="btn btn-sm btn-primary">Back up now</button>
					</div>
				</div>
				<BackupSchedule ref="backupSchedule" :app-id="application.id" />
				<p v-if="!backups" class="text-sm text-base-content/60">Loading…</p>
				<BackupList v-else :backups="backups" />
			</div>

			<!-- File Management -->
			<div v-if="editableFiles && editableFiles.length" class="card p-4 bg-base-200">
				<div class="flex items-center justify-between mb-4">
					<h3 class="font-semibold text-base-content">Configuration Files</h3>
					<button 
							@click="loadEditableFiles()"
							:disabled="filesLoading"
							class="px-3 py-1 text-xs btn btn-secondary rounded flex items-center gap-1 disabled:opacity-50"
					>
						<Icon 
								:name="filesLoading ? 'mdi:loading' : 'mdi:refresh'" 
								:size="14" 
								:class="filesLoading ? 'animate-spin' : ''" 
						/>
						Refresh
					</button>
				</div>
				<div class="grid grid-cols-1 md:grid-cols-2 lg:grid-cols-3 gap-4">
					<div 
							v-for="file in editableFiles" 
							:key="file.path"
							@click="openFileEditor(file)"
							class="p-3 border border-base-300 rounded hover:bg-base-300 cursor-pointer transition-colors"
					>
						<div class="flex items-center gap-2 mb-2">
							<Icon :name="getFileIcon(file.path)" size="20" class="text-primary-500" />
							<h4 class="font-medium text-base-content">{{ file.path }}</h4>
						</div>
						<p class="text-xs text-base-content/60">{{ file.description }}</p>
					</div>
				</div>
			</div>

			<!-- Status & Logs -->
			<div class="grid grid-cols-1 md:grid-cols-2 gap-6">
				<!-- Containers -->
				<div v-if="application.runtime === 'docker'" class="card p-4 bg-base-200">
					<h3 class="font-semibold text-base-content mb-3">Containers</h3>
					<div v-if="!liveApp" class="text-center py-4">
						<Icon name="mdi:loading" size="24" class="animate-spin text-base-content/60 mx-auto mb-2" />
						<p class="text-base-content/60 text-sm">Checking status...</p>
					</div>
					<div v-else class="space-y-2 text-sm">
						<p v-if="getStatusHelp(liveApp.status)" class="text-base-content/60">{{ getStatusHelp(liveApp.status) }}</p>
						<p v-if="!liveApp.containers.length" class="text-base-content/60">This app has no containers</p>
						<div v-for="c in liveApp.containers" :key="c.id" class="bg-base-300 p-3 rounded space-y-2">
							<div class="flex justify-between gap-4">
								<div class="min-w-0">
									<div class="font-medium">{{ c.service || c.name }}</div>
									<div class="text-xs font-mono text-base-content/60 truncate" :title="c.image">{{ c.image }}</div>
								</div>
								<div class="text-right text-xs flex-shrink-0">
									<div :class="getContainerClass(c)" class="font-medium">{{ getContainerState(c) }}</div>
									<div v-if="c.started_at" class="text-base-content/60">since {{ formatDate(c.started_at) }}</div>
									<div v-if="c.restarts" class="text-warning">{{ c.restarts }} restarts</div>
								</div>
							</div>
							<div v-if="c.memory !== undefined" class="flex gap-6 text-xs">
								<span title="100% is one CPU core">
									<span class="text-base-content/60">CPU</span>
									{{ c.cpu_percent === undefined ? '…' : `${c.cpu_percent.toFixed(1)}%` }}
								</span>
								<span>
									<span class="text-base-content/60">Memory</span>
									{{ formatBytes(c.memory) }}<template v-if="c.memory_limit"> of {{ formatBytes(c.memory_limit) }}</template>
								</span>
							</div>
						</div>
					</div>
				</div>

				<!-- Recent Logs -->
				<div class="card p-4 bg-base-200">
					<div class="flex items-center justify-between mb-3">
						<h3 class="font-semibold text-base-content">Recent Logs</h3>
						<button 
								@click="loadLogs()"
								:disabled="logsLoading"
								class="px-3 py-1 text-xs btn btn-secondary rounded flex items-center gap-1 disabled:opacity-50"
						>
							<Icon 
									:name="logsLoading ? 'mdi:loading' : 'mdi:refresh'" 
									:size="14" 
									:class="logsLoading ? 'animate-spin' : ''" 
							/>
							Refresh
						</button>
					</div>
					<div v-if="logsLoading" class="text-center py-4">
						<Icon name="mdi:loading" size="20" class="animate-spin text-base-content/60 mx-auto mb-2" />
						<p class="text-base-content/60 text-sm">Loading logs...</p>
					</div>
					<div v-else-if="logs" class="space-y-1">
						<div 
								v-for="(log, index) in logs.slice(-10)" 
								:key="index"
								class="text-xs font-mono bg-base-300 p-2 rounded border-l-4"
								:class="getLogLevelClass(log)"
						>
							{{ log }}
						</div>
					</div>
					<div v-else class="text-center py-4">
						<p class="text-base-content/60 text-sm">No logs available</p>
					</div>
				</div>
			</div>
		</div>

		<!-- Error State -->
		<div v-else class="text-center py-12">
			<Icon name="mdi:alert-circle" size="64" class="text-red-500 mx-auto mb-4" />
			<h3 class="text-red-500 text-lg font-medium mb-2">Application Not Found</h3>
			<p class="text-base-content/60 mb-4">The application you're looking for doesn't exist or you don't have permission to view it.</p>
			<button @click="navigateTo('/applications')" class="px-6 py-2 btn btn-primary rounded-md">
				Back to Applications
			</button>
		</div>
	</div>

	<!-- Delete Confirmation Dialog -->
	<NativeDialog v-model="showDeleteDialog">
			<div class="space-y-4">
				<h2 class="text-base-content font-semibold text-lg">Delete Application</h2>
				<p class="text-base-content/60">Are you sure you want to delete this application? This action cannot be undone. Its backups are kept; you can download and delete them on the Backups page.</p>
				
				<div class="space-y-2">
					<label class="flex items-center gap-2">
						<input 
								type="checkbox" 
								v-model="deleteKeepData" 
								class="rounded border-base-300 text-primary-500 focus:ring-primary-500"
						>
						<span class="text-base-content/80">Keep database and configuration files</span>
					</label>
				</div>

				<div class="flex justify-end gap-2 pt-4">
					<button @click="showDeleteDialog = false" 
							class="px-4 py-2 text-base-content/70 hover:text-base-content transition-colors">
						Cancel
					</button>
					<button 
							@click="deleteApplication()"
							:disabled="deleteLoading"
							class="px-4 py-2 btn btn-error rounded flex items-center gap-2 disabled:opacity-50"
					>
						<Icon 
								:name="deleteLoading ? 'mdi:loading' : 'mdi:delete'" 
								:size="16" 
								:class="deleteLoading ? 'animate-spin' : ''" 
						/>
						Delete Application
					</button>
				</div>
			</div>
		</NativeDialog>

	<!-- Command Execution Dialog -->
	<NativeDialog v-model="showCommandDialog">
		<div class="space-y-4">
			<h2 class="text-base-content font-semibold text-lg flex items-center gap-2">
				<Icon
					v-if="commandResult"
					:name="commandResult.success ? 'mdi:check-circle' : 'mdi:alert-circle'"
					:class="commandResult.success ? 'text-success' : 'text-error'"
					size="22"
				/>
				Execute: {{ currentCommand?.label }}
			</h2>
			<p v-if="!commandResult && !commandLoading" class="text-base-content/60 text-sm">{{ currentCommand?.help }}</p>
			
			<!-- Input for arguments -->
			<div v-if="!commandResult && !commandLoading && currentCommand?.args && currentCommand.args.length" class="space-y-4">
				<div v-for="argKey in currentCommand.args" :key="argKey" class="space-y-2 text-left">
					<label class="block text-sm font-medium text-base-content/80">
						{{ argKey }}
					</label>
					<input 
						type="text" 
						v-model="commandArgsMap[argKey]" 
						class="w-full p-2 bg-base-300 border border-base-300 rounded text-sm text-base-content focus:outline-none focus:ring-1 focus:ring-primary-500" 
						:placeholder="`Enter ${argKey}...`"
						@keyup.enter="runCommandExecution()"
					/>
				</div>
			</div>

			<!-- Loading state -->
			<div v-if="commandLoading" class="text-center py-6">
				<Icon name="mdi:loading" size="32" class="animate-spin text-base-content/60 mx-auto mb-4" />
				<p class="text-base-content/60">Executing command...</p>
			</div>
			
			<!-- Execution Result -->
			<div v-else-if="commandResult" class="space-y-3">
				<!-- Success / Error Alert -->
				<div
					:class="commandResult.success
						? 'alert alert-success border border-success/30 text-success-content p-3 rounded-lg'
						: 'alert alert-error/10 border border-error/30 text-error p-3 rounded-lg'"
				>
					<p class="text-sm font-medium">
						{{ commandResult.message || commandResult.error || (commandResult.success ? 'Command executed successfully' : 'Failed to execute command') }}
					</p>
				</div>

				<!-- Output Log -->
				<div v-if="commandResult.output" class="mt-2">
					<div class="text-[11px] font-semibold text-base-content/60 mb-1">Output:</div>
					<pre class="bg-base-100 border border-base-300 rounded p-2 text-xs font-mono text-base-content/90 whitespace-pre-wrap max-h-72 overflow-y-auto">{{ commandResult.output }}</pre>
				</div>

				<!-- Error Details Log -->
				<div v-if="commandResult.details" class="mt-2">
					<div class="text-[11px] font-semibold text-error/80 mb-1">Error Details:</div>
					<pre class="bg-error/10 border border-error/20 rounded p-2 text-xs font-mono text-error whitespace-pre-wrap max-h-48 overflow-y-auto">{{ commandResult.details }}</pre>
				</div>
			</div>
		</div>
		
		<div class="flex justify-end pt-4 border-t border-base-300 gap-2">
			<button 
				v-if="!commandResult && !commandLoading && currentCommand?.args && currentCommand.args.length"
				@click="runCommandExecution()" 
				class="px-4 py-2 btn btn-primary rounded"
			>
				Run Command
			</button>
			<button @click="showCommandDialog = false" 
					class="px-4 py-2 btn btn-secondary rounded">
				Close
			</button>
		</div>
	</NativeDialog>

	<!-- File Editor Dialog -->
	<NativeDialog v-model="showFileEditorDialog">
		<div class="space-y-4">
			<h2 class="text-base-content font-semibold text-lg">
				Edit: {{ currentFile?.path }}
			</h2>
			
			<div v-if="fileSaving" class="text-center py-4">
				<Icon name="mdi:loading" size="32" class="animate-spin text-base-content/60 mx-auto mb-4" />
				<p class="text-base-content/60">Saving file...</p>
			</div>
			
			<div v-else class="space-y-3">
				<div>
					<h4 class="font-medium text-base-content mb-2">File Content:</h4>
					<textarea
							v-model="fileContent"
							class="w-full h-96 p-3 bg-base-300 border border-base-300 rounded font-mono text-sm"
							:placeholder="`Editing ${currentFile?.path}...`"
					></textarea>
				</div>
			</div>
		</div>
		
		<div class="flex justify-end pt-4 border-t border-base-300 gap-2">
			<button @click="showFileEditorDialog = false" 
					class="px-4 py-2 text-base-content/70 hover:text-base-content transition-colors">
				Cancel
			</button>
			<button 
					@click="saveFile()"
					:disabled="fileSaving"
					class="px-4 py-2 btn btn-primary rounded flex items-center gap-2 disabled:opacity-50"
			>
				<Icon 
						:name="fileSaving ? 'mdi:loading' : 'mdi:content-save'" 
						:size="16" 
						:class="fileSaving ? 'animate-spin' : ''" 
				/>
				Save File
			</button>
		</div>
	</NativeDialog>
</template>

<script setup>
const application = ref(null)
useHead({
  title: () => application.value?.display_name ? `App: ${application.value.display_name}` : 'Application Details'
})
const commands = ref(null)
const editableFiles = ref([])
const liveApp = ref(null)
const logs = ref([])
const loading = ref(true)
const statusLoading = ref(false)
const updateLoading = ref(false)
const webConfigLoading = ref(false)
const logsLoading = ref(false)
const filesLoading = ref(false)
const deleteLoading = ref(false)
const commandLoading = ref(false)
const commandResult = ref(null)
const commandArgsMap = ref({})
const showDeleteDialog = ref(false)
const showCommandDialog = ref(false)
const showFileEditorDialog = ref(false)
const currentCommand = ref(null)
const currentFile = ref(null)
const fileContent = ref('')
const fileSaving = ref(false)
const deleteKeepData = ref(false)

const snackbar = useSnackbar()
const route = useRoute()
const router = useRouter()

// Load application details
const loadApplication = async () => {
	const appId = route.params.id
	if (!appId) return

	loading.value = true
	try {
		const response = await useNuxtApp().$axiosApi.get(`/applications/${appId}`)
		application.value = response.data.data
		commands.value = response.data.commands || null
	} catch (error) {
		console.error('Failed to load application:', error)
		snackbar.add({
			type: "error",
			text: "Failed to load application details"
		})
	} finally {
		loading.value = false
	}
}

// Load editable files
const loadEditableFiles = async () => {
	if (!application.value) return

	filesLoading.value = true
	try {
		const response = await useNuxtApp().$axiosApi.get(`/applications/${application.value.id}/files`)
		editableFiles.value = response.data.files || []
	} catch (error) {
		console.error('Failed to load editable files:', error)
		snackbar.add({
			type: "error",
			text: "Failed to load editable files"
		})
	} finally {
		filesLoading.value = false
	}
}

// Open file editor
const openFileEditor = async (file) => {
	if (!application.value || !file) return

	currentFile.value = file
	fileContent.value = ''
	
	// Construct full file path
	const fullPath = `${application.value.path}/${file.path}`
	
	try {
		const response = await useNuxtApp().$axiosApi.post('/filemanager/read', {
			path: fullPath
		})
		fileContent.value = response.data || ''
		showFileEditorDialog.value = true
	} catch (error) {
		console.error('Failed to load file:', error)
		snackbar.add({
			type: "error",
			text: `Failed to load ${file.path}`
		})
	}
}

// Save file
const saveFile = async () => {
	if (!application.value || !currentFile.value) return

	fileSaving.value = true
	
	// Construct full file path
	const fullPath = `${application.value.path}/${currentFile.value.path}`
	
	try {
		const response = await useNuxtApp().$axiosApi.post('/filemanager/write', {
			path: fullPath,
			content: fileContent.value
		})
		
		if (response.data.message) {
			snackbar.add({
				type: "success",
				text: `${currentFile.value.path} saved successfully`
			})
			showFileEditorDialog.value = false
		} else {
			throw new Error(response.data.error || "Failed to save file")
		}
	} catch (error) {
		console.error('Failed to save file:', error)
		snackbar.add({
			type: "error",
			text: `Failed to save ${currentFile.value.path}`
		})
	} finally {
		fileSaving.value = false
	}
}

// Status, containers and their resource usage
useLive(`app:${route.params.id}`, (app) => {
	liveApp.value = app
	if (application.value) application.value.status = app.status
})

// Backups
const backups = ref(null)
const stopForBackup = ref(false)
const startingBackup = ref(false)
const backupSchedule = ref(null)
useLive(`backups:${route.params.id}`, (data) => {
	// The next run changes when a scheduled backup starts
	if (backups.value && data[0]?.trigger === 'scheduled' && data[0].id !== backups.value[0]?.id) backupSchedule.value?.reload()
	backups.value = data
})
const backupRunning = computed(() => startingBackup.value ||
	(backups.value || []).some(b => [b.status, b.restore_status].some(status => ['queued', 'running'].includes(status))))

const startBackup = async () => {
	startingBackup.value = true
	try {
		await useNuxtApp().$axiosApi.post(`/applications/${application.value.id}/backups`, { stop_app: stopForBackup.value })
	} catch (error) {
		snackbar.add({ type: "error", text: error.data?.error || error.message })
	} finally {
		startingBackup.value = false
	}
}

// Load application logs
const loadLogs = async () => {
	if (!application.value) return

	logsLoading.value = true
	try {
		const response = await useNuxtApp().$axiosApi.get(`/applications/${application.value.id}/logs`, { params: { lines: 50 } })
		logs.value = response.data.logs ? response.data.logs.split('\n') : []
	} catch (error) {
		console.error('Failed to load logs:', error)
		snackbar.add({
			type: "error",
			text: "Failed to load logs"
		})
	} finally {
		logsLoading.value = false
	}
}

// Application actions
const toggleAppStatus = async () => {
	if (!application.value || statusLoading.value) return

	statusLoading.value = true
	const action = isAppActive(application.value.status) ? 'stop' : 'start'

	try {
		const response = await useNuxtApp().$axiosApi.post(`/applications/${application.value.id}/${action}`)
		
		if (response.data.success) {
			application.value.status = response.data.status
			snackbar.add({
				type: "success",
				text: action === 'start' ? 'Application started' : 'Application stopped'
			})
		} else {
			throw new Error(response.data.message || `Failed to ${action} application`)
		}
	} catch (error) {
		console.error(`Failed to ${action} application:`, error)
		snackbar.add({
			type: "error",
			text: `Failed to ${action} application`
		})
	} finally {
		statusLoading.value = false
	}
}

const restartApp = async () => {
	if (!application.value || statusLoading.value) return

	statusLoading.value = true
	try {
		const response = await useNuxtApp().$axiosApi.post(`/applications/${application.value.id}/restart`)
		
		if (response.data.success) {
			application.value.status = response.data.status
			snackbar.add({
				type: "success",
				text: "Application restarted successfully"
			})
		} else {
			throw new Error(response.data.message || "Failed to restart application")
		}
	} catch (error) {
		console.error('Failed to restart application:', error)
		snackbar.add({
			type: "error",
			text: "Failed to restart application"
		})
	} finally {
		statusLoading.value = false
	}
}

const updateApp = async () => {
	if (!application.value || updateLoading.value) return

	updateLoading.value = true
	try {
		const response = await useNuxtApp().$axiosApi.post(`/applications/${application.value.id}/update`)
		
		if (response.data.success) {
			application.value.status = response.data.status
			snackbar.add({
				type: "success",
				text: "Application updated successfully"
			})
			if (response.data.warning) {
				snackbar.add({ type: "warning", text: response.data.warning })
			}
		} else {
			throw new Error(response.data.message || "Failed to update application")
		}
	} catch (error) {
		console.error('Failed to update application:', error)
		snackbar.add({
			type: "error",
			text: "Failed to update application"
		})
	} finally {
		updateLoading.value = false
	}
}

const republishWebConfig = async () => {
	if (!application.value || webConfigLoading.value) return

	webConfigLoading.value = true
	try {
		const response = await useNuxtApp().$axiosApi.post(`/applications/${application.value.id}/republish-webconfig`)
		
		if (response.data.success) {
			snackbar.add({
				type: "success",
				text: response.data.message || "Web configuration republished and reloaded successfully"
			})
		} else {
			throw new Error(response.data.message || response.data.error || "Failed to republish web configuration")
		}
	} catch (error) {
		console.error('Failed to republish web configuration:', error)
		snackbar.add({
			type: "error",
			text: error.data?.details || error.data?.error || error.message || "Failed to republish web configuration"
		})
	} finally {
		webConfigLoading.value = false
	}
}

const deleteApplication = async () => {
	if (!application.value || deleteLoading.value) return

	deleteLoading.value = true
	try {
		const params = deleteKeepData.value ? { keep_data: 'true' } : {}
		const response = await useNuxtApp().$axiosApi.delete(`/applications/${application.value.id}`, { params })
		
		if (response.data.success) {
			snackbar.add({
				type: "success",
				text: response.data.message || "Application deleted successfully"
			})
			navigateTo('/applications')
		} else {
			throw new Error(response.data.message || "Failed to delete application")
		}
	} catch (error) {
		console.error('Failed to delete application:', error)
		snackbar.add({
			type: "error",
			text: error.data?.details || error.data?.error || error.message || "Failed to delete application"
		})
	} finally {
		deleteLoading.value = false
		showDeleteDialog.value = false
	}
}

const executeCommand = async (commandKey, command) => {
	if (!application.value || commandLoading.value) return

	currentCommand.value = { ...command, key: commandKey }
	commandResult.value = null
	commandArgsMap.value = {}

	// Initialize keys in commandArgsMap
	if (command.args && command.args.length) {
		command.args.forEach(key => {
			commandArgsMap.value[key] = ''
		})
		showCommandDialog.value = true
	} else {
		showCommandDialog.value = true
		await runCommandExecution()
	}
}

const runCommandExecution = async () => {
	if (!application.value || !currentCommand.value || commandLoading.value) return

	// Validation check for required array args
	if (currentCommand.value.args && currentCommand.value.args.length) {
		for (const key of currentCommand.value.args) {
			if (!commandArgsMap.value[key]) {
				snackbar.add({
					type: "error",
					text: `"${key}" is required.`
				})
				return
			}
		}
	}

	commandLoading.value = true
	commandResult.value = null

	try {
		const payload = {
			command: currentCommand.value.key,
			args: commandArgsMap.value
		}
		const response = await useNuxtApp().$axiosApi.post(`/applications/${application.value.id}/command`, payload)
		commandResult.value = response.data

		if (response.data.success) {
			snackbar.add({
				type: "success",
				text: response.data.message || `Command "${currentCommand.value.label}" executed successfully`
			})
		}
	} catch (error) {
		console.error('Failed to execute command:', error)
		commandResult.value = error.data || { error: error.message || 'Failed to execute command' }
		snackbar.add({
			type: "error",
			text: commandResult.value.error || 'Failed to execute command'
		})
	} finally {
		commandLoading.value = false
	}
}

// Utility functions
const getAppIcon = (provider) => {
	const iconMap = {
		'wordpress': 'skill-icons:wordpress',
		'laravel': 'skill-icons:laravel-dark',
		'php': 'skill-icons:php-dark',
		'nodejs': 'skill-icons:nodejs-dark',
		'golang': 'skill-icons:golang',
		'python': 'skill-icons:python-dark',
		'ghost': 'skill-icons:ghost',
		'static': 'mdi:language-html5',
		'umami': 'skill-icons:javascript',
		'erpnext': 'skill-icons:javascript',
		'custom': 'skill-icons:docker',
		'docker': 'skill-icons:docker',
	}
	return iconMap[provider?.toLowerCase()] || 'mdi:application-outline'
}

const getCommandIcon = (commandKey) => {
	const iconMap = {
		'backup': 'mdi:database-export',
		'optimize': 'mdi:tune',
		'cache_clear': 'mdi:broom',
		'migrate': 'mdi:database-sync',
		'deploy': 'mdi:rocket-launch',
		'build': 'mdi:hammer',
		'test': 'mdi:test-tube',
		'restart': 'mdi:restart',
		'stop': 'mdi:stop',
		'start': 'mdi:play'
	}
	return iconMap[commandKey] || 'mdi:cog'
}

// Use default file icon for all files (no specific mapping)
const getFileIcon = () => {
	return 'mdi:file-document'
}

const getLogLevelClass = (log) => {
	const lowerLog = log.toLowerCase()
	if (lowerLog.includes('error')) return 'border-red-500'
	if (lowerLog.includes('warn')) return 'border-yellow-500'
	if (lowerLog.includes('info')) return 'border-blue-500'
	return 'border-gray-500'
}

const formatDate = (dateString) => {
	if (!dateString) return 'Never'
	return new Date(dateString).toLocaleString()
}

// Load on mount
onMounted(async () => {
	await loadApplication() // the others need the application
	loadLogs()
	loadEditableFiles()
})
</script>

<style scoped>
.card {
	transition: all 0.2s ease;
}

.card:hover {
	box-shadow: 0 4px 6px -1px rgba(0, 0, 0, 0.1), 0 2px 4px -1px rgba(0, 0, 0, 0.06);
}

.animate-spin {
	animation: spin 1s linear infinite;
}

@keyframes spin {
	from { transform: rotate(0deg); }
	to { transform: rotate(360deg); }
}
</style>
