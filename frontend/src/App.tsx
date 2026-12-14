import { BrowserRouter, Navigate, Route, Routes } from 'react-router'
import { AuthProvider } from './auth/AuthContext'
import { RedirectIfAuthenticated, RequireAuth, RequirePlatformAdmin } from './auth/guards'
import { AdminLayout } from './layout/AdminLayout'
import { OrgLayout } from './layout/OrgLayout'
import { AdminDashboardPage } from './pages/AdminDashboardPage'
import { ApiKeysPage } from './pages/ApiKeysPage'
import { LoginPage, RegisterPage } from './pages/AuthPages'
import { EventDetailPage } from './pages/EventDetailPage'
import { EventsPage } from './pages/EventsPage'
import { ExecutionDetailPage } from './pages/ExecutionDetailPage'
import { ExecutionsPage } from './pages/ExecutionsPage'
import { Home } from './pages/Home'
import { NotFound } from './pages/NotFound'
import { OverviewPage } from './pages/OverviewPage'
import { SettingsPage } from './pages/SettingsPage'
import { EditWorkflowPage, NewWorkflowPage } from './pages/WorkflowEditorPage'
import { WorkflowDetailPage } from './pages/WorkflowDetailPage'
import { WorkflowsPage } from './pages/WorkflowsPage'

function App() {
  return (
    <BrowserRouter>
      <AuthProvider>
        <Routes>
          <Route
            path="/login"
            element={
              <RedirectIfAuthenticated>
                <LoginPage />
              </RedirectIfAuthenticated>
            }
          />
          <Route
            path="/register"
            element={
              <RedirectIfAuthenticated>
                <RegisterPage />
              </RedirectIfAuthenticated>
            }
          />
          <Route
            path="/"
            element={
              <RequireAuth>
                <Home />
              </RequireAuth>
            }
          />
          <Route
            path="/orgs/:orgId"
            element={
              <RequireAuth>
                <OrgLayout />
              </RequireAuth>
            }
          >
            <Route index element={<OverviewPage />} />
            <Route path="events" element={<EventsPage />} />
            <Route path="events/:eventId" element={<EventDetailPage />} />
            <Route path="workflows" element={<WorkflowsPage />} />
            <Route path="workflows/new" element={<NewWorkflowPage />} />
            <Route path="workflows/:workflowId" element={<WorkflowDetailPage />} />
            <Route path="workflows/:workflowId/edit" element={<EditWorkflowPage />} />
            <Route path="executions" element={<ExecutionsPage />} />
            <Route path="executions/:executionId" element={<ExecutionDetailPage />} />
            <Route path="api-keys" element={<ApiKeysPage />} />
            <Route path="settings" element={<SettingsPage />} />
            <Route path="*" element={<NotFound />} />
          </Route>
          <Route
            path="/admin"
            element={
              <RequireAuth>
                <RequirePlatformAdmin>
                  <AdminLayout />
                </RequirePlatformAdmin>
              </RequireAuth>
            }
          >
            <Route index element={<AdminDashboardPage />} />
            <Route path="*" element={<NotFound />} />
          </Route>
          <Route path="/orgs" element={<Navigate to="/" replace />} />
          <Route path="*" element={<NotFound />} />
        </Routes>
      </AuthProvider>
    </BrowserRouter>
  )
}

export default App
