import { Navigate, Outlet, useLocation } from 'react-router'
import { useMe } from '../api/hooks'
import { errorMessage } from '../api/client'

function Checking() {
  return (
    <div className="page-state" role="status">
      Checking your session…
    </div>
  )
}

/** Renders child routes for a signed-in user; sends visitors to log in. */
export function RequireUser() {
  const { data: me, isPending, error } = useMe()
  const location = useLocation()
  if (isPending) return <Checking />
  if (error) return <div className="page-state error">{errorMessage(error)}</div>
  if (!me) return <Navigate to={`/login?next=${encodeURIComponent(location.pathname + location.search)}`} replace />
  return <Outlet />
}

/** Renders child routes for admins only. The API checks the role too;
 * this only keeps customers from seeing a page that cannot load. */
export function RequireAdmin() {
  const { data: me, isPending, error } = useMe()
  const location = useLocation()
  if (isPending) return <Checking />
  if (error) return <div className="page-state error">{errorMessage(error)}</div>
  if (!me) return <Navigate to={`/login?next=${encodeURIComponent(location.pathname)}`} replace />
  if (me.role !== 'admin') {
    return (
      <section className="page narrow">
        <p className="eyebrow">Staff only</p>
        <h1 className="page-title">This area is for bakery staff.</h1>
        <p className="muted">You're signed in as a customer. Log in with the demo admin account to see the order board.</p>
      </section>
    )
  }
  return <Outlet />
}
