import { BrowserRouter, Routes, Route, Navigate } from 'react-router-dom'
import { AuthProvider } from '@/contexts/AuthContext'
import { ThemeProvider } from '@/contexts/ThemeContext'
import { OsiAuthProvider } from '@/contexts/OsiAuthContext'
import { AppLayout } from '@/components/layout/AppLayout'
import { ProtectedRoute } from '@/components/layout/ProtectedRoute'
import { ChangePasswordDialog } from '@/components/auth/ChangePasswordDialog'
import { Toaster } from '@/components/ui/toaster'
import { LoginPage } from '@/pages/LoginPage'
import { OAuthCallbackPage } from '@/pages/OAuthCallbackPage'
import { lazy, Suspense } from 'react'
import { Skeleton } from '@/components/ui/skeleton'

const DashboardPage = lazy(() => import('@/pages/DashboardPage'))
const WorkspacesPage = lazy(() => import('@/pages/WorkspacesPage'))
const WorkspaceDetailPage = lazy(() => import('@/pages/WorkspaceDetailPage'))
const RunDetailPage = lazy(() => import('@/pages/RunDetailPage'))
const NotFoundPage = lazy(() => import('@/pages/NotFoundPage'))
const ProjectsPage = lazy(() => import('@/pages/ProjectsPage'))
const ProjectDetailPage = lazy(() => import('@/pages/ProjectDetailPage'))
const SettingsPage = lazy(() => import('@/pages/SettingsPage'))
const CreateWorkspacePage = lazy(() => import('@/pages/CreateWorkspacePage'))
const VCSCallbackPage = lazy(() => import('@/pages/VCSCallbackPage'))
const MigrationWizardPage = lazy(() => import('@/pages/MigrationWizardPage'))
const AccountSettingsPage = lazy(() => import('@/pages/AccountSettingsPage'))
const CliTokenCreatePage = lazy(() => import('@/pages/CliTokenCreatePage'))

function PageLoader() {
  return (
    <div className="flex items-center justify-center p-12">
      <Skeleton className="h-64 w-full max-w-2xl" />
    </div>
  )
}

function App() {
  return (
    <BrowserRouter>
      <ThemeProvider>
        <AuthProvider>
          <OsiAuthProvider>
            <Routes>
              <Route path="/login" element={<LoginPage />} />
              <Route path="/auth/callback" element={<OAuthCallbackPage />} />
              <Route
                path="/*"
                element={
                  <ProtectedRoute>
                    <AppLayout>
                      <ChangePasswordDialog />
                      <Suspense fallback={<PageLoader />}>
                        <Routes>
                          <Route path="/" element={<DashboardPage />} />
                          <Route path="/workspaces" element={<WorkspacesPage />} />
                          <Route path="/workspaces/:id" element={<WorkspaceDetailPage />} />
                          <Route path="/runs/:id" element={<RunDetailPage />} />
                          <Route path="/projects" element={<ProjectsPage />} />
                          <Route path="/projects/:id" element={<ProjectDetailPage />} />
                          <Route path="/projects/:projectId/workspaces/new" element={<CreateWorkspacePage />} />
                          <Route path="/org" element={<Navigate to="/settings?tab=org" replace />} />
                          <Route path="/settings" element={<SettingsPage />} />
                          <Route path="/settings/vcs/callback" element={<VCSCallbackPage />} />
                          <Route path="/migration" element={<MigrationWizardPage />} />
                          <Route path="/account" element={<AccountSettingsPage />} />
                          <Route path="/cli/token-create" element={<CliTokenCreatePage />} />
                          <Route path="*" element={<NotFoundPage />} />
                        </Routes>
                      </Suspense>
                    </AppLayout>
                  </ProtectedRoute>
                }
              />
            </Routes>
            <Toaster />
          </OsiAuthProvider>
        </AuthProvider>
      </ThemeProvider>
    </BrowserRouter>
  )
}

export default App
