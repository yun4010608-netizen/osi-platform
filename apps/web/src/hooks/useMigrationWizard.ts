import { useState, useCallback } from 'react'
import type { TFCProject, TFCWorkspace } from '@/types/migration'

export type WizardStep = 1 | 2 | 3 | 4 | 5

export interface MigrationWizardState {
  step: WizardStep
  apiKey: string
  organizations: string[]
  selectedOrganization: string
  selectedProject: TFCProject | null
  workspaces: TFCWorkspace[]
  selectedWorkspaceIds: string[]
  targetProjectId: string
  vcsProviderId: string
  jobId: string | null
}

const initialState: MigrationWizardState = {
  step: 1,
  apiKey: '',
  organizations: [],
  selectedOrganization: '',
  selectedProject: null,
  workspaces: [],
  selectedWorkspaceIds: [],
  targetProjectId: '',
  vcsProviderId: '',
  jobId: null,
}

export function useMigrationWizard() {
  const [state, setState] = useState<MigrationWizardState>(initialState)

  const setStep = useCallback((step: WizardStep) => {
    setState(prev => ({ ...prev, step }))
  }, [])

  const setApiKey = useCallback((apiKey: string) => {
    setState(prev => ({ ...prev, apiKey }))
  }, [])

  const setOrganizations = useCallback((organizations: string[]) => {
    setState(prev => ({ ...prev, organizations }))
  }, [])

  const setSelectedOrganization = useCallback((selectedOrganization: string) => {
    setState(prev => ({ ...prev, selectedOrganization }))
  }, [])

  const setSelectedProject = useCallback((selectedProject: TFCProject | null) => {
    setState(prev => ({ ...prev, selectedProject }))
  }, [])

  const setWorkspaces = useCallback((workspaces: TFCWorkspace[]) => {
    setState(prev => ({ ...prev, workspaces }))
  }, [])

  const setSelectedWorkspaceIds = useCallback((selectedWorkspaceIds: string[]) => {
    setState(prev => ({ ...prev, selectedWorkspaceIds }))
  }, [])

  const toggleWorkspace = useCallback((id: string) => {
    setState(prev => ({
      ...prev,
      selectedWorkspaceIds: prev.selectedWorkspaceIds.includes(id)
        ? prev.selectedWorkspaceIds.filter(wid => wid !== id)
        : [...prev.selectedWorkspaceIds, id],
    }))
  }, [])

  const toggleAllWorkspaces = useCallback(() => {
    setState(prev => ({
      ...prev,
      selectedWorkspaceIds:
        prev.selectedWorkspaceIds.length === prev.workspaces.length
          ? []
          : prev.workspaces.map(w => w.id),
    }))
  }, [])

  const setTargetProjectId = useCallback((targetProjectId: string) => {
    setState(prev => ({ ...prev, targetProjectId }))
  }, [])

  const setVcsProviderId = useCallback((vcsProviderId: string) => {
    setState(prev => ({ ...prev, vcsProviderId }))
  }, [])

  const setJobId = useCallback((jobId: string | null) => {
    setState(prev => ({ ...prev, jobId }))
  }, [])

  const reset = useCallback(() => {
    setState(initialState)
  }, [])

  return {
    ...state,
    setStep,
    setApiKey,
    setOrganizations,
    setSelectedOrganization,
    setSelectedProject,
    setWorkspaces,
    setSelectedWorkspaceIds,
    toggleWorkspace,
    toggleAllWorkspaces,
    setTargetProjectId,
    setVcsProviderId,
    setJobId,
    reset,
  }
}
