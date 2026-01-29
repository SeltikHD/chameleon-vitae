<script setup lang="ts">
import { apiFetch } from '~/composables/useApiFetch'
import type {
  ResumeResponse,
  TailorResumeRequest,
  UpdateResumeRequest,
  ResumeContentDTO
} from '~/types/api'

definePageMeta({
  layout: 'dashboard'
})

const route = useRoute()
const router = useRouter()
const toast = useToast()

// State
const resume = ref<ResumeResponse | null>(null)
const isLoading = ref(true)
const error = ref<string | null>(null)
const isDownloading = ref(false)
const isRegenerating = ref(false)
const isRetailoring = ref(false)
const isSaving = ref(false)
const showDeleteModal = ref(false)
const isDeleting = ref(false)
const hasUnsavedChanges = ref(false)

// Editor state
const editedContent = ref<ResumeContentDTO | null>(null)
const editedNotes = ref('')
const editedTargetPages = ref(1)
const editedTargetLanguage = ref({ label: 'English', value: 'en' })
const editedJobDescription = ref('')

// UI state
const activeTab = ref('content')
const showJsonEditor = ref(false)
const jsonEditorContent = ref('')
const pdfPreviewUrl = ref<string | null>(null)
const isLoadingPreview = ref(false)

const resumeId = computed(() => route.params.id as string)

// Language options
const languageOptions = [
  { label: 'English', value: 'en' },
  { label: 'Portuguese (Brazil)', value: 'pt-br' },
  { label: 'Spanish', value: 'es' },
  { label: 'French', value: 'fr' },
  { label: 'German', value: 'de' }
]

// Computed
const statusColor = computed(() => {
  switch (resume.value?.status) {
    case 'draft':
      return 'warning'
    case 'generated':
      return 'info'
    case 'reviewed':
      return 'success'
    default:
      return 'neutral'
  }
})

const formattedDate = computed(() => {
  if (!resume.value?.created_at) return ''
  return new Date(resume.value.created_at).toLocaleDateString('en-US', {
    year: 'numeric',
    month: 'short',
    day: 'numeric',
    hour: '2-digit',
    minute: '2-digit'
  })
})

const formattedUpdatedDate = computed(() => {
  if (!resume.value?.updated_at) return ''
  return new Date(resume.value.updated_at).toLocaleDateString('en-US', {
    year: 'numeric',
    month: 'short',
    day: 'numeric',
    hour: '2-digit',
    minute: '2-digit'
  })
})

const totalExperienceBullets = computed(() => {
  if (!editedContent.value) return 0
  return editedContent.value.experiences.reduce((sum, exp) => sum + exp.bullets.length, 0)
})

const totalProjectBullets = computed(() => {
  if (!editedContent.value?.projects) return 0
  return editedContent.value.projects.reduce((sum, proj) => sum + proj.bullets.length, 0)
})

// Lifecycle
onMounted(async () => {
  await fetchResume()
})

// Watch for changes
watch(
  [editedContent, editedNotes, editedTargetPages, editedTargetLanguage, editedJobDescription],
  () => {
    hasUnsavedChanges.value = true
  },
  { deep: true }
)

// Methods
async function fetchResume() {
  isLoading.value = true
  error.value = null

  try {
    const response = await apiFetch<ResumeResponse>(`/resumes/${resumeId.value}`)
    resume.value = response
    initializeEditor(response)
    hasUnsavedChanges.value = false
    await loadPdfPreview()
  } catch (err) {
    console.error('[ResumeEditor] Failed to fetch resume:', err)
    error.value = err instanceof Error ? err.message : 'Failed to load resume'
  } finally {
    isLoading.value = false
  }
}

function initializeEditor(res: ResumeResponse) {
  editedNotes.value = res.notes || ''
  editedTargetPages.value = res.target_pages || 1
  editedJobDescription.value = res.job_description || ''

  // Find matching language option
  const langOption = languageOptions.find((l) => l.value === res.target_language)
  editedTargetLanguage.value = langOption || { label: 'English', value: 'en' }

  // Deep clone generated content for editing
  if (res.generated_content) {
    editedContent.value = structuredClone(res.generated_content)
    jsonEditorContent.value = JSON.stringify(res.generated_content, null, 2)
  } else {
    editedContent.value = null
    jsonEditorContent.value = ''
  }
}

async function loadPdfPreview() {
  if (!resume.value) return

  isLoadingPreview.value = true
  try {
    const response = await apiFetch<Blob>(`/resumes/${resumeId.value}/pdf`, {
      responseType: 'blob'
    })
    if (pdfPreviewUrl.value) {
      globalThis.URL.revokeObjectURL(pdfPreviewUrl.value)
    }
    pdfPreviewUrl.value = globalThis.URL.createObjectURL(response)
  } catch (err) {
    console.error('[ResumeEditor] Failed to load PDF preview:', err)
  } finally {
    isLoadingPreview.value = false
  }
}

async function saveChanges() {
  if (!resume.value) return

  isSaving.value = true
  try {
    // Parse JSON if in JSON editor mode
    let contentToSave = editedContent.value
    if (showJsonEditor.value && jsonEditorContent.value) {
      try {
        contentToSave = JSON.parse(jsonEditorContent.value)
      } catch {
        toast.add({
          title: 'Invalid JSON',
          description: 'Please fix the JSON syntax errors before saving.',
          color: 'error',
          icon: 'i-heroicons-exclamation-circle'
        })
        isSaving.value = false
        return
      }
    }

    const request: UpdateResumeRequest = {
      job_description: editedJobDescription.value,
      target_language: editedTargetLanguage.value.value,
      target_pages: editedTargetPages.value,
      notes: editedNotes.value || null,
      generated_content: contentToSave
    }

    const updated = await apiFetch<ResumeResponse>(`/resumes/${resumeId.value}`, {
      method: 'PUT',
      body: request
    })

    resume.value = updated
    initializeEditor(updated)
    hasUnsavedChanges.value = false

    toast.add({
      title: 'Changes Saved',
      description: 'Your resume has been updated successfully.',
      color: 'success',
      icon: 'i-heroicons-check-circle'
    })

    await loadPdfPreview()
  } catch (err) {
    console.error('[ResumeEditor] Failed to save:', err)
    toast.add({
      title: 'Save Failed',
      description: 'Could not save changes. Please try again.',
      color: 'error',
      icon: 'i-heroicons-exclamation-circle'
    })
  } finally {
    isSaving.value = false
  }
}

async function retailorResume() {
  if (!resume.value) return

  isRetailoring.value = true
  try {
    const request: TailorResumeRequest = {
      max_bullets_per_job: 5
    }

    const updated = await apiFetch<ResumeResponse>(`/resumes/${resumeId.value}/tailor`, {
      method: 'POST',
      body: request
    })

    resume.value = updated
    initializeEditor(updated)
    hasUnsavedChanges.value = false

    toast.add({
      title: 'Resume Re-tailored',
      description: 'Your resume has been regenerated with fresh AI-optimized content.',
      color: 'success',
      icon: 'i-heroicons-sparkles'
    })

    await loadPdfPreview()
  } catch (err) {
    console.error('[ResumeEditor] Failed to retailor:', err)
    toast.add({
      title: 'Tailoring Failed',
      description: 'Could not regenerate the resume. Please try again.',
      color: 'error',
      icon: 'i-heroicons-exclamation-circle'
    })
  } finally {
    isRetailoring.value = false
  }
}

async function regeneratePDF() {
  if (!resume.value) return

  // Save changes first if there are any
  if (hasUnsavedChanges.value) {
    await saveChanges()
  }

  isRegenerating.value = true
  try {
    const response = await apiFetch<Blob>(`/resumes/${resumeId.value}/pdf?force_regenerate=true`, {
      responseType: 'blob'
    })

    if (pdfPreviewUrl.value) {
      globalThis.URL.revokeObjectURL(pdfPreviewUrl.value)
    }
    pdfPreviewUrl.value = globalThis.URL.createObjectURL(response)

    toast.add({
      title: 'PDF Regenerated',
      description: 'A fresh PDF has been generated with the ruthless page enforcement.',
      color: 'success',
      icon: 'i-heroicons-arrow-path'
    })
  } catch (err) {
    console.error('[ResumeEditor] Failed to regenerate PDF:', err)
    toast.add({
      title: 'Regeneration Failed',
      description: 'Could not regenerate PDF. Please try again.',
      color: 'error',
      icon: 'i-heroicons-exclamation-circle'
    })
  } finally {
    isRegenerating.value = false
  }
}

async function downloadPDF() {
  if (!resume.value) return

  isDownloading.value = true
  try {
    const response = await apiFetch<Blob>(`/resumes/${resumeId.value}/pdf`, {
      responseType: 'blob'
    })

    const url = globalThis.URL.createObjectURL(response)
    const link = document.createElement('a')
    link.href = url

    const jobTitle = resume.value.job_title || 'resume'
    const company = resume.value.company_name || ''
    const filename = company
      ? `${jobTitle.replaceAll(/\s+/g, '-')}_${company.replaceAll(/\s+/g, '-')}.pdf`
      : `${jobTitle.replaceAll(/\s+/g, '-')}.pdf`

    link.download = filename
    document.body.appendChild(link)
    link.click()
    link.remove()
    globalThis.URL.revokeObjectURL(url)

    toast.add({
      title: 'Downloaded',
      description: 'Your resume PDF has been downloaded.',
      color: 'success',
      icon: 'i-heroicons-arrow-down-tray'
    })
  } catch (err) {
    console.error('[ResumeEditor] Failed to download PDF:', err)
    toast.add({
      title: 'Download Failed',
      description: 'Could not generate PDF. Please try again.',
      color: 'error',
      icon: 'i-heroicons-exclamation-circle'
    })
  } finally {
    isDownloading.value = false
  }
}

async function deleteResume() {
  if (!resume.value) return

  isDeleting.value = true
  try {
    await apiFetch(`/resumes/${resumeId.value}`, {
      method: 'DELETE'
    })

    toast.add({
      title: 'Resume Deleted',
      description: 'The resume has been permanently deleted.',
      color: 'success',
      icon: 'i-heroicons-trash'
    })

    await router.push('/dashboard/resumes')
  } catch (err) {
    console.error('[ResumeEditor] Failed to delete resume:', err)
    toast.add({
      title: 'Delete Failed',
      description: 'Could not delete the resume. Please try again.',
      color: 'error',
      icon: 'i-heroicons-exclamation-circle'
    })
  } finally {
    isDeleting.value = false
    showDeleteModal.value = false
  }
}

// Bullet editing functions
function updateBulletContent(
  type: 'experience' | 'project',
  parentIndex: number,
  bulletIndex: number,
  newContent: string
) {
  if (!editedContent.value) return

  if (type === 'experience') {
    const experience = editedContent.value.experiences?.[parentIndex]
    if (experience && experience.bullets?.[bulletIndex]) {
      experience.bullets[bulletIndex].tailored_content = newContent
    }
  } else if (editedContent.value.projects) {
    const project = editedContent.value.projects?.[parentIndex]
    if (project && project.bullets?.[bulletIndex]) {
      project.bullets[bulletIndex].tailored_content = newContent
    }
  }
}

function removeBullet(type: 'experience' | 'project', parentIndex: number, bulletIndex: number) {
  if (!editedContent.value) return

  if (type === 'experience') {
    const experience = editedContent.value.experiences[parentIndex]
    if (experience && experience.bullets) {
      experience.bullets.splice(bulletIndex, 1)
    }
  } else if (editedContent.value.projects && editedContent.value.projects[parentIndex]) {
    editedContent.value.projects[parentIndex].bullets.splice(bulletIndex, 1)
  }
}

function removeExperience(index: number) {
  if (!editedContent.value) return
  editedContent.value.experiences.splice(index, 1)
}

function removeProject(index: number) {
  if (!editedContent.value?.projects) return
  editedContent.value.projects.splice(index, 1)
}

/**
 * Adds a new empty bullet to an experience or project.
 * This allows users to add content in the visual editor without using JSON.
 */
function addBullet(type: 'experience' | 'project', parentIndex: number) {
  if (!editedContent.value) return

  const newBullet = {
    bullet_id: `new-${Date.now()}-${Math.random().toString(36).substring(2, 9)}`,
    original_content: '',
    tailored_content: ''
  }

  if (type === 'experience') {
    const experience = editedContent.value.experiences[parentIndex]
    if (experience) {
      if (!experience.bullets) {
        experience.bullets = []
      }
      experience.bullets.push(newBullet)
    }
  } else if (editedContent.value.projects) {
    const project = editedContent.value.projects[parentIndex]
    if (project) {
      if (!project.bullets) {
        project.bullets = []
      }
      project.bullets.push(newBullet)
    }
  }
}

function toggleJsonEditor() {
  if (showJsonEditor.value) {
    try {
      editedContent.value = JSON.parse(jsonEditorContent.value)
      showJsonEditor.value = false
    } catch {
      toast.add({
        title: 'Invalid JSON',
        description: 'Please fix the JSON syntax errors before switching views.',
        color: 'error',
        icon: 'i-heroicons-exclamation-circle'
      })
    }
  } else {
    jsonEditorContent.value = JSON.stringify(editedContent.value, null, 2)
    showJsonEditor.value = true
  }
}

function formatStatus(status: string): string {
  return status.charAt(0).toUpperCase() + status.slice(1)
}

// Cleanup on unmount
onUnmounted(() => {
  if (pdfPreviewUrl.value) {
    globalThis.URL.revokeObjectURL(pdfPreviewUrl.value)
  }
})
</script>

<template>
  <div class="min-h-screen p-4 lg:p-6">
    <!-- Loading State -->
    <div
      v-if="isLoading"
      class="flex items-center justify-center min-h-100"
    >
      <div class="text-center">
        <UIcon
          name="i-heroicons-arrow-path"
          class="w-8 h-8 text-emerald-400 animate-spin mb-4"
        />
        <p class="text-zinc-400">Loading resume...</p>
      </div>
    </div>

    <!-- Error State -->
    <div
      v-else-if="error"
      class="max-w-2xl mx-auto text-center py-16"
    >
      <UIcon
        name="i-heroicons-exclamation-triangle"
        class="w-12 h-12 text-red-400 mx-auto mb-4"
      />
      <h2 class="text-xl font-semibold text-zinc-100 mb-2">Failed to Load Resume</h2>
      <p class="text-zinc-400 mb-6">{{ error }}</p>
      <div class="flex justify-center gap-4">
        <UButton
          variant="solid"
          color="primary"
          @click="fetchResume"
        >
          Retry
        </UButton>
        <UButton
          variant="ghost"
          color="neutral"
          to="/dashboard/resumes"
        >
          Back to Resumes
        </UButton>
      </div>
    </div>

    <!-- Resume Editor -->
    <div
      v-else-if="resume"
      class="max-w-full mx-auto"
    >
      <!-- Header -->
      <div class="flex flex-col lg:flex-row lg:items-center lg:justify-between gap-4 mb-6">
        <div class="flex items-start gap-4">
          <UButton
            variant="ghost"
            color="neutral"
            size="sm"
            icon="i-heroicons-arrow-left"
            to="/dashboard/resumes"
          />
          <div>
            <div class="flex items-center gap-3">
              <h1 class="text-xl font-bold text-zinc-100">
                {{ resume.job_title || 'Untitled Resume' }}
              </h1>
              <UBadge
                :color="statusColor"
                variant="subtle"
                size="sm"
              >
                {{ formatStatus(resume.status) }}
              </UBadge>
              <UBadge
                v-if="hasUnsavedChanges"
                color="warning"
                variant="subtle"
                size="sm"
              >
                Unsaved Changes
              </UBadge>
            </div>
            <div class="flex flex-wrap items-center gap-3 mt-1 text-sm text-zinc-400">
              <span
                v-if="resume.company_name"
                class="flex items-center gap-1"
              >
                <UIcon
                  name="i-heroicons-building-office-2"
                  class="w-4 h-4"
                />
                {{ resume.company_name }}
              </span>
              <span class="flex items-center gap-1">
                <UIcon
                  name="i-heroicons-calendar"
                  class="w-4 h-4"
                />
                {{ formattedDate }}
              </span>
            </div>
          </div>
        </div>

        <!-- Actions -->
        <div class="flex items-center gap-2 flex-wrap">
          <UButton
            variant="solid"
            color="primary"
            size="sm"
            icon="i-heroicons-check"
            :loading="isSaving"
            :disabled="!hasUnsavedChanges"
            @click="saveChanges"
          >
            Save Changes
          </UButton>
          <UButton
            variant="soft"
            color="primary"
            size="sm"
            icon="i-heroicons-arrow-path"
            :loading="isRegenerating"
            @click="regeneratePDF"
          >
            Regenerate PDF
          </UButton>
          <UButton
            variant="soft"
            color="secondary"
            size="sm"
            icon="i-heroicons-sparkles"
            :loading="isRetailoring"
            @click="retailorResume"
          >
            Re-tailor with AI
          </UButton>
          <UButton
            variant="ghost"
            color="neutral"
            size="sm"
            icon="i-heroicons-arrow-down-tray"
            :loading="isDownloading"
            @click="downloadPDF"
          >
            Download
          </UButton>
          <UButton
            variant="ghost"
            color="error"
            size="sm"
            icon="i-heroicons-trash"
            @click="showDeleteModal = true"
          />
        </div>
      </div>

      <!-- Main Content Grid -->
      <div class="grid grid-cols-1 xl:grid-cols-2 gap-4">
        <!-- Left Panel: Editor -->
        <div class="space-y-4">
          <!-- Settings Card -->
          <div class="bg-zinc-900 rounded-xl border border-zinc-800 p-4">
            <h3 class="text-sm font-semibold text-zinc-100 mb-3 flex items-center gap-2">
              <UIcon
                name="i-heroicons-cog-6-tooth"
                class="w-4 h-4 text-emerald-400"
              />
              Resume Settings
            </h3>
            <div class="grid grid-cols-1 md:grid-cols-3 gap-4">
              <!-- Target Language -->
              <div>
                <label class="block text-xs text-zinc-400 mb-1">Target Language</label>
                <USelectMenu
                  v-model="editedTargetLanguage"
                  :items="languageOptions"
                  option-attribute="label"
                  class="w-full"
                />
              </div>
              <!-- Target Pages -->
              <div>
                <label class="block text-xs text-zinc-400 mb-1">Target Pages</label>
                <UInput
                  v-model.number="editedTargetPages"
                  type="number"
                  :min="1"
                  :max="3"
                  placeholder="1"
                  class="w-full"
                />
              </div>
              <!-- Stats -->
              <div>
                <label class="block text-xs text-zinc-400 mb-1">Content Stats</label>
                <div class="flex gap-4 text-sm">
                  <span class="text-zinc-300">
                    <span class="text-emerald-400">{{ totalExperienceBullets }}</span> exp bullets
                  </span>
                  <span class="text-zinc-300">
                    <span class="text-violet-400">{{ totalProjectBullets }}</span> proj bullets
                  </span>
                </div>
              </div>
            </div>
          </div>

          <!-- Tabs -->
          <div class="bg-zinc-900 rounded-xl border border-zinc-800 overflow-hidden">
            <div class="flex border-b border-zinc-800">
              <button
                :class="[
                  'px-4 py-2 text-sm font-medium transition-colors',
                  activeTab === 'content'
                    ? 'text-emerald-400 border-b-2 border-emerald-400 bg-zinc-800/50'
                    : 'text-zinc-400 hover:text-zinc-200'
                ]"
                @click="activeTab = 'content'"
              >
                Content Editor
              </button>
              <button
                :class="[
                  'px-4 py-2 text-sm font-medium transition-colors',
                  activeTab === 'job'
                    ? 'text-emerald-400 border-b-2 border-emerald-400 bg-zinc-800/50'
                    : 'text-zinc-400 hover:text-zinc-200'
                ]"
                @click="activeTab = 'job'"
              >
                Job Description
              </button>
              <button
                :class="[
                  'px-4 py-2 text-sm font-medium transition-colors',
                  activeTab === 'notes'
                    ? 'text-emerald-400 border-b-2 border-emerald-400 bg-zinc-800/50'
                    : 'text-zinc-400 hover:text-zinc-200'
                ]"
                @click="activeTab = 'notes'"
              >
                Notes
              </button>
            </div>

            <div class="p-4">
              <!-- Content Editor Tab -->
              <div
                v-if="activeTab === 'content'"
                class="space-y-4"
              >
                <!-- JSON/Visual Toggle -->
                <div class="flex justify-end">
                  <UButton
                    variant="ghost"
                    color="neutral"
                    size="xs"
                    :icon="showJsonEditor ? 'i-heroicons-eye' : 'i-heroicons-code-bracket'"
                    @click="toggleJsonEditor"
                  >
                    {{ showJsonEditor ? 'Visual Editor' : 'JSON Editor' }}
                  </UButton>
                </div>

                <!-- JSON Editor -->
                <div v-if="showJsonEditor">
                  <UTextarea
                    v-model="jsonEditorContent"
                    :rows="25"
                    class="font-mono text-xs"
                    placeholder="Paste or edit JSON here..."
                  />
                </div>

                <!-- Visual Editor -->
                <div
                  v-else-if="editedContent"
                  class="space-y-6 max-h-140 overflow-y-auto pr-2"
                >
                  <!-- Summary -->
                  <div>
                    <label class="block text-xs text-zinc-400 mb-1">Professional Summary</label>
                    <UTextarea
                      v-model="editedContent.summary"
                      :rows="3"
                      placeholder="Professional summary..."
                    />
                  </div>

                  <!-- Experiences -->
                  <div>
                    <label class="block text-xs text-zinc-400 mb-2">
                      Experiences ({{ editedContent.experiences.length }})
                    </label>
                    <div class="space-y-3">
                      <div
                        v-for="(exp, expIndex) in editedContent.experiences"
                        :key="exp.experience_id"
                        class="bg-zinc-800/50 rounded-lg p-3"
                      >
                        <div class="flex justify-between items-start mb-2">
                          <div>
                            <h4 class="font-medium text-zinc-100 text-sm">{{ exp.title }}</h4>
                            <p class="text-xs text-zinc-400">{{ exp.organization }}</p>
                          </div>
                          <UButton
                            variant="ghost"
                            color="error"
                            size="xs"
                            icon="i-heroicons-x-mark"
                            @click="removeExperience(expIndex)"
                          />
                        </div>
                        <div class="space-y-2">
                          <div
                            v-for="(bullet, bulletIndex) in exp.bullets"
                            :key="bullet.bullet_id"
                            class="flex gap-2"
                          >
                            <UInput
                              :model-value="bullet.tailored_content || bullet.original_content"
                              class="flex-1 text-xs"
                              @update:model-value="
                                (val: string) =>
                                  updateBulletContent('experience', expIndex, bulletIndex, val)
                              "
                            />
                            <UButton
                              variant="ghost"
                              color="neutral"
                              size="xs"
                              icon="i-heroicons-trash"
                              @click="removeBullet('experience', expIndex, bulletIndex)"
                            />
                          </div>
                          <!-- Add Bullet Button -->
                          <UButton
                            variant="ghost"
                            color="primary"
                            size="xs"
                            icon="i-heroicons-plus"
                            class="w-full mt-1"
                            @click="addBullet('experience', expIndex)"
                          >
                            Add Bullet
                          </UButton>
                        </div>
                      </div>
                    </div>
                  </div>

                  <!-- Projects -->
                  <div v-if="editedContent.projects && editedContent.projects.length > 0">
                    <label class="block text-xs text-zinc-400 mb-2">
                      Projects ({{ editedContent.projects.length }})
                    </label>
                    <div class="space-y-3">
                      <div
                        v-for="(proj, projIndex) in editedContent.projects"
                        :key="proj.project_id"
                        class="bg-zinc-800/50 rounded-lg p-3"
                      >
                        <div class="flex justify-between items-start mb-2">
                          <div>
                            <h4 class="font-medium text-zinc-100 text-sm">{{ proj.name }}</h4>
                            <p class="text-xs text-zinc-400">
                              {{ proj.tech_stack?.join(', ') || 'No tech stack' }}
                            </p>
                          </div>
                          <UButton
                            variant="ghost"
                            color="error"
                            size="xs"
                            icon="i-heroicons-x-mark"
                            @click="removeProject(projIndex)"
                          />
                        </div>
                        <div class="space-y-2">
                          <div
                            v-for="(bullet, bulletIndex) in proj.bullets"
                            :key="bullet.bullet_id"
                            class="flex gap-2"
                          >
                            <UInput
                              :model-value="bullet.tailored_content || bullet.original_content"
                              class="flex-1 text-xs"
                              @update:model-value="
                                (val: string) =>
                                  updateBulletContent('project', projIndex, bulletIndex, val)
                              "
                            />
                            <UButton
                              variant="ghost"
                              color="neutral"
                              size="xs"
                              icon="i-heroicons-trash"
                              @click="removeBullet('project', projIndex, bulletIndex)"
                            />
                          </div>
                          <!-- Add Bullet Button -->
                          <UButton
                            variant="ghost"
                            color="primary"
                            size="xs"
                            icon="i-heroicons-plus"
                            class="w-full mt-1"
                            @click="addBullet('project', projIndex)"
                          >
                            Add Bullet
                          </UButton>
                        </div>
                      </div>
                    </div>
                  </div>

                  <!-- Skills -->
                  <div>
                    <label class="block text-xs text-zinc-400 mb-1">
                      Skills ({{ editedContent.skills?.length || 0 }})
                    </label>
                    <div class="flex flex-wrap gap-1">
                      <UBadge
                        v-for="skill in editedContent.skills"
                        :key="skill"
                        variant="subtle"
                        color="neutral"
                        size="sm"
                      >
                        {{ skill }}
                      </UBadge>
                    </div>
                  </div>
                </div>

                <!-- No Content -->
                <div
                  v-else
                  class="text-center py-8"
                >
                  <UIcon
                    name="i-heroicons-document"
                    class="w-12 h-12 text-zinc-600 mx-auto mb-4"
                  />
                  <p class="text-zinc-400 mb-4">No generated content yet.</p>
                  <UButton
                    variant="soft"
                    color="primary"
                    size="sm"
                    icon="i-heroicons-sparkles"
                    :loading="isRetailoring"
                    @click="retailorResume"
                  >
                    Generate Content
                  </UButton>
                </div>
              </div>

              <!-- Job Description Tab -->
              <div v-if="activeTab === 'job'">
                <UTextarea
                  v-model="editedJobDescription"
                  :rows="20"
                  placeholder="Paste the job description here..."
                  class="font-mono text-sm"
                />
              </div>

              <!-- Notes Tab -->
              <div v-if="activeTab === 'notes'">
                <UTextarea
                  v-model="editedNotes"
                  :rows="10"
                  placeholder="Add notes about this resume..."
                />
                <p class="mt-2 text-xs text-zinc-500">
                  Use notes to track your application status, interview feedback, etc.
                </p>
              </div>
            </div>
          </div>
        </div>

        <!-- Right Panel: PDF Preview -->
        <div class="bg-zinc-900 rounded-xl border border-zinc-800 overflow-hidden flex flex-col">
          <div class="flex items-center justify-between p-3 border-b border-zinc-800">
            <h3 class="text-sm font-semibold text-zinc-100 flex items-center gap-2">
              <UIcon
                name="i-heroicons-document"
                class="w-4 h-4 text-emerald-400"
              />
              PDF Preview
            </h3>
            <div class="text-xs text-zinc-400">
              Target: {{ editedTargetPages }} page{{ editedTargetPages > 1 ? 's' : '' }}
            </div>
          </div>
          <div class="flex-1 bg-zinc-950 min-h-150">
            <div
              v-if="isLoadingPreview"
              class="flex items-center justify-center h-full"
            >
              <UIcon
                name="i-heroicons-arrow-path"
                class="w-8 h-8 text-zinc-500 animate-spin"
              />
            </div>
            <iframe
              v-else-if="pdfPreviewUrl"
              :src="pdfPreviewUrl"
              class="w-full h-150 border-0"
              title="PDF Preview"
            />
            <div
              v-else
              class="flex items-center justify-center h-full"
            >
              <div class="text-center">
                <UIcon
                  name="i-heroicons-document"
                  class="w-12 h-12 text-zinc-700 mx-auto mb-2"
                />
                <p class="text-zinc-500 text-sm">No preview available</p>
                <UButton
                  variant="soft"
                  color="primary"
                  size="xs"
                  class="mt-2"
                  @click="loadPdfPreview"
                >
                  Load Preview
                </UButton>
              </div>
            </div>
          </div>
        </div>
      </div>

      <!-- Metadata Footer -->
      <div
        class="mt-4 p-3 bg-zinc-900/50 rounded-xl border border-zinc-800/50 text-xs text-zinc-500"
      >
        <div class="flex flex-wrap gap-4">
          <span>Created: {{ formattedDate }}</span>
          <span v-if="resume.updated_at !== resume.created_at"
            >Updated: {{ formattedUpdatedDate }}</span
          >
          <span>Score: {{ resume.score || 0 }}%</span>
          <span>ID: {{ resume.id }}</span>
        </div>
      </div>
    </div>

    <!-- Delete Confirmation Modal -->
    <UModal v-model:open="showDeleteModal">
      <template #content>
        <div class="p-6">
          <div class="flex items-center gap-3 mb-4">
            <div class="p-2 bg-red-500/10 rounded-full">
              <UIcon
                name="i-heroicons-exclamation-triangle"
                class="w-6 h-6 text-red-400"
              />
            </div>
            <h3 class="text-lg font-semibold text-zinc-100">Delete Resume</h3>
          </div>

          <p class="text-zinc-400 mb-6">
            Are you sure you want to delete this resume? This action cannot be undone.
          </p>

          <div class="flex justify-end gap-3">
            <UButton
              variant="ghost"
              color="neutral"
              @click="showDeleteModal = false"
            >
              Cancel
            </UButton>
            <UButton
              variant="solid"
              color="error"
              :loading="isDeleting"
              @click="deleteResume"
            >
              Delete Resume
            </UButton>
          </div>
        </div>
      </template>
    </UModal>
  </div>
</template>
