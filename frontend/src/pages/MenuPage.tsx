import { useEffect, useMemo, useState } from 'react'
import { useNavigate } from 'react-router'
import { errorMessage, isApiError } from '../api/client'
import { useCheckout, useMe, useMenu } from '../api/hooks'
import type { Product } from '../api/types'
import { cartCount, cartLines } from '../cart/cart'
import { useCart } from '../cart/CartContext'
import { longDate, pickupLabel } from '../lib/dates'
import { formatMoney } from '../lib/money'

function initials(name: string): string {
  return name
    .split(/\s+/)
    .filter(Boolean)
    .map((w) => w[0])
    .join('')
    .slice(0, 3)
}

function ProductCard({ product, currency, inBasket, onAdd }: { product: Product; currency: string; inBasket: number; onAdd: () => void }) {
  const left = product.remaining - inBasket
  const canAdd = !product.soldOut && left > 0
  return (
    <article className={`product${product.soldOut ? ' is-sold-out' : ''}`} data-testid={`product-${product.slug}`}>
      <div className={`product-art ${product.accent}`}>
        <span>{product.category}</span>
        <b aria-hidden="true">{initials(product.name)}</b>
        {product.soldOut ? (
          <em className="stock-flag">Sold out</em>
        ) : product.remaining <= 5 ? (
          <em className="stock-flag low">Only {product.remaining} left</em>
        ) : null}
      </div>
      <div className="product-info">
        <div>
          <p className="product-category">{product.category}</p>
          <h3>{product.name}</h3>
          <p className="product-description">{product.description}</p>
        </div>
        <div className="product-buy">
          <strong>{formatMoney(product.priceMinor, currency)}</strong>
          <button className="add-button" onClick={onAdd} disabled={!canAdd} aria-label={`Add ${product.name}`}>
            +
          </button>
        </div>
      </div>
    </article>
  )
}

export function MenuPage() {
  const { cart, dispatch } = useCart()
  const menu = useMenu(cart.pickupDate)
  const { data: me } = useMe()
  const checkout = useCheckout()
  const navigate = useNavigate()
  const [category, setCategory] = useState('All')

  const data = menu.data
  // A basket saved yesterday may point at a day that is no longer open.
  // Only a settled answer for the day asked about counts: while another
  // day's menu stands in as a placeholder, or a refetch is under way, its
  // list of days may be out of date and lead straight back to a closed day.
  const settled = data !== undefined && !menu.isPlaceholderData && !menu.isFetching
  useEffect(() => {
    if (settled && data && (!cart.pickupDate || !data.pickupDates.includes(cart.pickupDate))) {
      dispatch({ type: 'setDate', date: data.pickupDates[0] ?? data.date })
    }
  }, [settled, data, cart.pickupDate, dispatch])

  // The server refuses a day that has closed (a basket saved on an earlier
  // day, or a tab left open past midnight), so that day's menu never loads.
  // Forget the saved day and keep the items: the menu is then asked for
  // without a date and the effect above picks the first open day. Only a
  // saved day is cleared, so this cannot loop; any other error is shown with
  // "Try again".
  const dayClosed = cart.pickupDate !== null && isApiError(menu.error, 'invalid_date')
  useEffect(() => {
    if (dayClosed) dispatch({ type: 'clearDate' })
  }, [dayClosed, dispatch])

  const products = useMemo(() => data?.products ?? [], [data])
  const byId = useMemo(() => new Map(products.map((p) => [p.id, p])), [products])
  const categories = useMemo(() => ['All', ...new Set(products.map((p) => p.category))], [products])
  const visible = category === 'All' ? products : products.filter((p) => p.category === category)
  const currency = data?.currency ?? 'NGN'

  const lines = cartLines(cart).map((l) => ({ ...l, product: byId.get(l.productId) }))
  const problems = lines.filter((l) => !l.product || l.product.remaining < l.quantity)
  // An estimate for the basket only; the server prices the real order.
  const subtotal = lines.reduce((sum, l) => sum + (l.product ? l.product.priceMinor * l.quantity : 0), 0)
  const count = cartCount(cart)
  const pickupDate = cart.pickupDate ?? data?.date ?? ''

  const placeOrder = () => {
    if (!me) {
      navigate('/login?next=%2F%23order')
      return
    }
    checkout.mutate(
      { items: cartLines(cart), pickupDate },
      {
        onSuccess: ({ order }) => {
          dispatch({ type: 'clear' })
          navigate(`/orders/${order.id}?pay=1`)
        },
        onError: (err) => {
          // The day closed while the basket waited: move to an open day and
          // keep the items, as for the menu.
          if (isApiError(err, 'invalid_pickup_date')) dispatch({ type: 'clearDate' })
        },
      },
    )
  }

  return (
    <main>
      <section className="intro">
        <div>
          <p className="eyebrow">Small batch, made daily</p>
          <h1>
            The good stuff
            <br />
            <em>starts here.</em>
          </h1>
          <p className="intro-copy">Order ahead for pickup. Each bake is made in a limited daily batch, so when it's gone, it's gone.</p>
        </div>
        <div className="intro-stamp" aria-hidden="true">
          <span>Baked</span>
          <strong>with care</strong>
          <span>since 2018</span>
        </div>
      </section>

      <div className="workspace">
        <section className="catalog" aria-label="Bakery menu">
          <div className="section-heading">
            <div>
              <p className="eyebrow">{data ? longDate(pickupDate || data.date) : "Today's counter"}</p>
              <h2>Find your favourite</h2>
            </div>
            <span className="item-total">{products.filter((p) => !p.soldOut).length} available</span>
          </div>

          {data && (
            <div className="date-picker" role="group" aria-label="Pickup day">
              {data.pickupDates.map((d) => (
                <button key={d} className={d === pickupDate ? 'active' : ''} aria-pressed={d === pickupDate} onClick={() => dispatch({ type: 'setDate', date: d })}>
                  {pickupLabel(d, data.pickupDates[0])}
                </button>
              ))}
            </div>
          )}

          <nav className="filters" aria-label="Product categories">
            {categories.map((item) => (
              <button className={category === item ? 'active' : ''} key={item} onClick={() => setCategory(item)}>
                {item}
              </button>
            ))}
          </nav>

          {menu.isPending ? (
            <div className="page-state" role="status">
              Loading today's bakes…
            </div>
          ) : menu.isError ? (
            <div className="page-state error" role="alert">
              <p>{errorMessage(menu.error)}</p>
              <button className="link-button" onClick={() => menu.refetch()}>
                Try again
              </button>
            </div>
          ) : products.length === 0 ? (
            <div className="page-state">Nothing on the menu for this day yet.</div>
          ) : (
            <div className="product-grid">
              {visible.map((product) => (
                <ProductCard
                  key={product.id}
                  product={product}
                  currency={currency}
                  inBasket={cart.items[String(product.id)] ?? 0}
                  onAdd={() => dispatch({ type: 'add', productId: product.id, limit: product.remaining })}
                />
              ))}
            </div>
          )}
        </section>

        <aside className="order-panel" id="order" aria-label="Your basket">
          <div className="order-header">
            <div>
              <p className="eyebrow">Your basket</p>
              <h2>Ready when you are</h2>
            </div>
            <span className="basket-count">{count} items</span>
          </div>

          {lines.length === 0 ? (
            <div className="empty-order">
              <div className="empty-icon">+</div>
              <p>
                Your order is waiting
                <br />
                for something lovely.
              </p>
              <span>Add a bake to get started.</span>
            </div>
          ) : (
            <div className="order-lines">
              {lines.map((line) => (
                <div className="order-line" key={line.productId}>
                  <div>
                    <h3>{line.product?.name ?? 'Unavailable item'}</h3>
                    {line.product ? (
                      <span>{formatMoney(line.product.priceMinor, currency)} each</span>
                    ) : (
                      <span className="warn">Not on the menu this day</span>
                    )}
                    {line.product && line.product.remaining < line.quantity && (
                      <span className="warn">
                        {line.product.remaining === 0 ? 'Sold out this day' : `Only ${line.product.remaining} left this day`}
                      </span>
                    )}
                  </div>
                  <div className="quantity">
                    <button onClick={() => dispatch({ type: 'remove', productId: line.productId })} aria-label={`Remove one ${line.product?.name ?? 'item'}`}>
                      -
                    </button>
                    <b>{line.quantity}</b>
                    <button
                      onClick={() => dispatch({ type: 'add', productId: line.productId, limit: line.product?.remaining ?? 0 })}
                      disabled={!line.product || line.quantity >= line.product.remaining}
                      aria-label={`Add one ${line.product?.name ?? 'item'}`}
                    >
                      +
                    </button>
                  </div>
                  <strong>{line.product ? formatMoney(line.product.priceMinor * line.quantity, currency) : '—'}</strong>
                </div>
              ))}
            </div>
          )}

          <div className="order-footer">
            <div className="total-row">
              <span>Subtotal</span>
              <strong>{formatMoney(subtotal, currency)}</strong>
            </div>
            <p className="pickup-note">
              {pickupDate ? `Pickup ${data ? pickupLabel(pickupDate, data.pickupDates[0]).toLowerCase() : ''}, ${longDate(pickupDate)}.` : ''} Pickup is free; we'll
              have it boxed at the counter. The total is confirmed when you check out.
            </p>
            {checkout.isError && (
              <p className="form-error" role="alert">
                {errorMessage(checkout.error)}
                {isApiError(checkout.error, 'sold_out') && ' The menu now shows the latest stock.'}
                {isApiError(checkout.error, 'invalid_pickup_date') && ' The menu now shows the days that are open.'}
              </p>
            )}
            {problems.length > 0 && <p className="form-error">Some items aren't available in that quantity for this day.</p>}
            <button className="checkout-button" disabled={!lines.length || problems.length > 0 || checkout.isPending} onClick={placeOrder}>
              {checkout.isPending ? 'Reserving your bakes…' : me ? 'Check out' : 'Log in to check out'} <span>-&gt;</span>
            </button>
            {lines.length > 0 && (
              <button className="link-button clear-basket" onClick={() => dispatch({ type: 'clear' })}>
                Empty basket
              </button>
            )}
          </div>
        </aside>
      </div>
    </main>
  )
}
