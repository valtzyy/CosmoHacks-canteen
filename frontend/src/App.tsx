import type { ReactNode } from 'react'
import { Navigate, Route, Routes } from 'react-router-dom'
import Layout from './components/Layout'
import { homeFor, useAuth } from './lib/auth'
import type { Role } from './lib/types'
import AdminStats from './pages/AdminStats'
import Login from './pages/Login'
import OrderDetail from './pages/student/OrderDetail'
import MyOrders from './pages/student/MyOrders'
import VendorList from './pages/student/VendorList'
import VendorMenu from './pages/student/VendorMenu'
import VendorDashboard from './pages/vendor/VendorDashboard'

function RequireRole({ role, children }: { role: Role; children: ReactNode }) {
  const { user } = useAuth()
  if (!user) return <Navigate to="/login" replace />
  if (user.role !== role) return <Navigate to={homeFor(user)} replace />
  return <Layout>{children}</Layout>
}

export default function App() {
  const { user } = useAuth()
  return (
    <Routes>
      <Route path="/login" element={user ? <Navigate to={homeFor(user)} replace /> : <Login />} />
      <Route path="/student" element={<RequireRole role="student"><VendorList /></RequireRole>} />
      <Route path="/student/vendors/:id" element={<RequireRole role="student"><VendorMenu /></RequireRole>} />
      <Route path="/student/orders" element={<RequireRole role="student"><MyOrders /></RequireRole>} />
      <Route path="/student/orders/:id" element={<RequireRole role="student"><OrderDetail /></RequireRole>} />
      <Route path="/vendor" element={<RequireRole role="vendor"><VendorDashboard /></RequireRole>} />
      <Route path="/admin" element={<RequireRole role="admin"><AdminStats /></RequireRole>} />
      <Route path="*" element={<Navigate to={user ? homeFor(user) : '/login'} replace />} />
    </Routes>
  )
}
