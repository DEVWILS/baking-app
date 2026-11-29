import { useState, type FormEvent } from 'react'
import { errorMessage } from '../../api/client'
import { useAdminProducts, useCreateProduct, useSetStock, useUpdateProduct } from '../../api/hooks'
import { ACCENTS, type Accent, type AdminProduct, type ProductInput } from '../../api/types'
import { pickupLabel } from '../../lib/dates'
import { formatMoney, minorToInput, parseMoneyInput } from '../../lib/money'
import { AdminTabs } from './AdminTabs'

export function AdminMenuPage() {
  const [date, setDate] = useState<string | null>(null)
  const products = useAdminProducts(date)
  const data = products.data
  const day = date ?? data?.date ?? null

  return (
    <main className="page wide">
      <AdminTabs />
      <p className="eyebrow">Staff</p>
      <h1 className="page-title">Menu and stock</h1>

      {data && (
        <div className="date-picker" role="group" aria-label="Stock day">
          {data.pickupDates.map((d) => (
            <button key={d} className={d === day ? 'active' : ''} aria-pressed={d === day} onClick={() => setDate(d)}>
              {pickupLabel(d, data.pickupDates[0])}
            </button>
          ))}
        </div>
      )}

      {products.isPending ? (
        <div className="page-state">Loading products…</div>
      ) : products.isError ? (
        <div className="page-state error">{errorMessage(products.error)}</div>
      ) : (
        <div className="admin-products">
          {data!.products.map((p) => (
            <ProductRow key={`${p.id}:${p.stock?.date ?? 'none'}`} product={p} day={day!} currency={data!.currency} />
          ))}
        </div>
      )}

      <NewProductForm />
    </main>
  )
}

function ProductRow({ product, day, currency }: { product: AdminProduct; day: string; currency: string }) {
  const update = useUpdateProduct()
  const setStock = useSetStock()
  const [name, setName] = useState(product.name)
  const [price, setPrice] = useState(minorToInput(product.priceMinor))
  const [category, setCategory] = useState(product.category)
  const [description, setDescription] = useState(product.description)
  const [batch, setBatch] = useState(String(product.dailyCapacity))
  const [capacity, setCapacity] = useState(String(product.stock?.capacity ?? product.dailyCapacity))
  const [formError, setFormError] = useState<string | null>(null)

  const save = (e: FormEvent) => {
    e.preventDefault()
    const priceMinor = parseMoneyInput(price)
    const dailyCapacity = Number(batch)
    if (priceMinor === null) return setFormError('Enter the price in naira, like 2500 or 2500.50.')
    if (!Number.isInteger(dailyCapacity) || dailyCapacity < 0) return setFormError('The daily batch must be a whole number.')
    setFormError(null)
    const input: ProductInput = {}
    if (name.trim() !== product.name) input.name = name.trim()
    if (category.trim() !== product.category) input.category = category.trim()
    if (description.trim() !== product.description) input.description = description.trim()
    if (priceMinor !== product.priceMinor) input.priceMinor = priceMinor
    if (dailyCapacity !== product.dailyCapacity) input.dailyCapacity = dailyCapacity
    if (Object.keys(input).length) update.mutate({ id: product.id, input })
  }

  const saveStock = () => {
    const n = Number(capacity)
    if (!Number.isInteger(n) || n < 0) return setFormError('Stock must be a whole number.')
    setFormError(null)
    setStock.mutate({ productId: product.id, date: day, capacity: n })
  }

  const reserved = product.stock?.reserved ?? 0
  return (
    <section className={`admin-product${product.active ? '' : ' inactive'}`} aria-label={product.name}>
      <form onSubmit={save} className="admin-product-form">
        <div className={`swatch ${product.accent}`} aria-hidden="true" />
        <label>
          Name
          <input value={name} onChange={(e) => setName(e.target.value)} />
        </label>
        <label>
          Category
          <input value={category} onChange={(e) => setCategory(e.target.value)} />
        </label>
        <label>
          Price (₦)
          <input inputMode="decimal" value={price} onChange={(e) => setPrice(e.target.value)} aria-describedby={`price-${product.id}`} />
          <span className="hint" id={`price-${product.id}`}>
            {parseMoneyInput(price) !== null ? formatMoney(parseMoneyInput(price)!, currency) : 'Not a price'}
          </span>
        </label>
        <label>
          Daily batch
          <input inputMode="numeric" value={batch} onChange={(e) => setBatch(e.target.value)} />
        </label>
        <label className="wide-field">
          Description
          <input value={description} onChange={(e) => setDescription(e.target.value)} />
        </label>
        <div className="row-actions">
          <button className="primary-button small" type="submit" disabled={update.isPending}>
            Save
          </button>
          <button
            className="link-button"
            type="button"
            disabled={update.isPending}
            onClick={() => update.mutate({ id: product.id, input: { active: !product.active } })}
          >
            {product.active ? 'Take off menu' : 'Put back on menu'}
          </button>
        </div>
      </form>

      <div className="stock-editor">
        <span className="muted">Stock for {day}</span>
        {product.active ? (
          <>
            <label>
              Capacity
              <input inputMode="numeric" value={capacity} onChange={(e) => setCapacity(e.target.value)} />
            </label>
            <span>{reserved} reserved</span>
            <button className="link-button" type="button" onClick={saveStock} disabled={setStock.isPending}>
              Set stock
            </button>
          </>
        ) : (
          <span className="muted">Not on sale</span>
        )}
      </div>

      {(formError || update.isError || setStock.isError) && (
        <p className="form-error" role="alert">
          {formError ?? errorMessage(update.error ?? setStock.error)}
        </p>
      )}
      {(update.isSuccess || setStock.isSuccess) && !formError && <p className="saved">Saved.</p>}
    </section>
  )
}

function NewProductForm() {
  const create = useCreateProduct()
  const [slug, setSlug] = useState('')
  const [name, setName] = useState('')
  const [category, setCategory] = useState('')
  const [price, setPrice] = useState('')
  const [batch, setBatch] = useState('12')
  const [accent, setAccent] = useState<Accent>('wheat')
  const [description, setDescription] = useState('')
  const [formError, setFormError] = useState<string | null>(null)

  const submit = (e: FormEvent) => {
    e.preventDefault()
    const priceMinor = parseMoneyInput(price)
    if (priceMinor === null) return setFormError('Enter the price in naira, like 2500 or 2500.50.')
    setFormError(null)
    create.mutate(
      { slug: slug.trim(), name: name.trim(), category: category.trim(), priceMinor, dailyCapacity: Number(batch), accent, description: description.trim() },
      {
        onSuccess: () => {
          setSlug('')
          setName('')
          setCategory('')
          setPrice('')
          setDescription('')
        },
      },
    )
  }

  return (
    <section className="new-product">
      <h2>Add a product</h2>
      <form className="admin-product-form" onSubmit={submit}>
        <label>
          Name
          <input
            value={name}
            onChange={(e) => {
              setName(e.target.value)
              setSlug(
                e.target.value
                  .toLowerCase()
                  .replace(/[^a-z0-9]+/g, '-')
                  .replace(/^-+|-+$/g, ''),
              )
            }}
            required
          />
        </label>
        <label>
          Slug
          <input value={slug} onChange={(e) => setSlug(e.target.value)} required pattern="[a-z0-9]+(-[a-z0-9]+)*" />
        </label>
        <label>
          Category
          <input value={category} onChange={(e) => setCategory(e.target.value)} required />
        </label>
        <label>
          Price (₦)
          <input inputMode="decimal" value={price} onChange={(e) => setPrice(e.target.value)} required />
        </label>
        <label>
          Daily batch
          <input inputMode="numeric" value={batch} onChange={(e) => setBatch(e.target.value)} />
        </label>
        <label>
          Colour
          <select value={accent} onChange={(e) => setAccent(e.target.value as Accent)}>
            {ACCENTS.map((a) => (
              <option key={a} value={a}>
                {a}
              </option>
            ))}
          </select>
        </label>
        <label className="wide-field">
          Description
          <input value={description} onChange={(e) => setDescription(e.target.value)} />
        </label>
        <div className="row-actions">
          <button className="primary-button small" type="submit" disabled={create.isPending}>
            Add product
          </button>
        </div>
      </form>
      {(formError || create.isError) && (
        <p className="form-error" role="alert">
          {formError ?? errorMessage(create.error)}
        </p>
      )}
      {create.isSuccess && <p className="saved">Added. It's on the menu for every open day.</p>}
    </section>
  )
}
