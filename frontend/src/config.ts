// Build-time settings. Nothing secret belongs here: everything in a Vite
// bundle is public.

const env = import.meta.env

export const demoAccounts = {
  customer: {
    email: env.VITE_DEMO_CUSTOMER_EMAIL || 'customer@demo.crumbandhearth.test',
    password: env.VITE_DEMO_CUSTOMER_PASSWORD || 'demo-customer-pass',
  },
  admin: {
    email: env.VITE_DEMO_ADMIN_EMAIL || 'admin@demo.crumbandhearth.test',
    password: env.VITE_DEMO_ADMIN_PASSWORD || 'demo-admin-pass',
  },
}

/** Show the demo accounts on the login page. On by default for the demo. */
export const showDemoAccounts = env.VITE_SHOW_DEMO_ACCOUNTS !== 'false'
