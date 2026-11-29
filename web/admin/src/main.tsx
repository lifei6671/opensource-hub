import { StrictMode } from 'react'
import { createRoot } from 'react-dom/client'
import { createBrowserRouter, Navigate } from 'react-router'
import { RouterProvider } from 'react-router/dom'
import './index.css'
import App, { AdminWorkspace } from './App'

const router = createBrowserRouter([{ path: '/admin', element: <App />, children: [
  { index: true, element: <Navigate to="/admin/apps" replace /> },
  { path: ':section', element: <AdminWorkspace /> },
  { path: ':section/new', element: <AdminWorkspace /> },
  { path: ':section/:id/edit', element: <AdminWorkspace /> },
  { path: 'sources/*', element: <AdminWorkspace /> },
  { path: '*', element: <AdminWorkspace /> },
] }])
createRoot(document.getElementById('root')!).render(<StrictMode><RouterProvider router={router} /></StrictMode>)
