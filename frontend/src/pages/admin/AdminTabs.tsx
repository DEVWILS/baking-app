import { NavLink } from 'react-router'

export function AdminTabs() {
  return (
    <nav className="admin-tabs" aria-label="Admin">
      <NavLink to="/admin" end>
        Order board
      </NavLink>
      <NavLink to="/admin/menu">Menu and stock</NavLink>
    </nav>
  )
}
