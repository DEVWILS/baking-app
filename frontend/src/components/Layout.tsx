import { Link, NavLink, Outlet, useLocation, useNavigate } from 'react-router'
import { useLogout, useMe } from '../api/hooks'
import { cartCount } from '../cart/cart'
import { useCart } from '../cart/CartContext'

export function DemoBanner() {
  return (
    <div className="demo-banner" role="note">
      <strong>Demo store</strong>
      <span>Test payments only. No real money is charged and no bakes are made.</span>
    </div>
  )
}

export function Layout() {
  const { data: me } = useMe()
  const logout = useLogout()
  const navigate = useNavigate()
  const location = useLocation()
  const { cart } = useCart()
  const count = cartCount(cart)

  const goToBasket = () => {
    const scroll = () => document.getElementById('order')?.scrollIntoView({ behavior: 'smooth' })
    if (location.pathname === '/') scroll()
    else {
      navigate('/')
      window.setTimeout(scroll, 60)
    }
  }

  return (
    <>
      <DemoBanner />
      <div className="app-shell">
        <header className="topbar">
          <Link className="brand" to="/" aria-label="Crumb and Hearth home">
            <span className="brand-mark">C</span>
            <span>Crumb &amp; Hearth</span>
          </Link>
          <nav className="topnav" aria-label="Main">
            <NavLink to="/" end>
              Menu
            </NavLink>
            {me && <NavLink to="/orders">Orders</NavLink>}
            {me?.role === 'admin' && <NavLink to="/admin">Admin</NavLink>}
          </nav>
          <div className="topbar-actions">
            {me ? (
              <>
                <span className="topbar-user" title={me.email}>
                  {me.name}
                </span>
                <button
                  className="link-button"
                  disabled={logout.isPending}
                  onClick={() => logout.mutate(undefined, { onSettled: () => navigate('/') })}
                >
                  Log out
                </button>
              </>
            ) : (
              <NavLink to="/login">Log in</NavLink>
            )}
            <button className="cart-jump" onClick={goToBasket} aria-label={`Basket, ${count} items`}>
              Basket <span>{count}</span>
            </button>
          </div>
        </header>
        <Outlet />
        <footer>
          <span>Crumb &amp; Hearth</span>
          <span>Made with flour, time, and a little patience. A fictional bakery.</span>
          <span>Pickup 7:00 – 16:00, Lagos</span>
        </footer>
      </div>
    </>
  )
}
