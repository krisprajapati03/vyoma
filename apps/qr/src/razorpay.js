// Opens Razorpay's own payment window. Its script is loaded only when a guest really pays online.
let loading = null
function load() {
  loading ||= new Promise((ok, no) => {
    const s = document.createElement('script')
    s.src = 'https://checkout.razorpay.com/v1/checkout.js'
    s.onload = () => ok()
    s.onerror = () => { loading = null; s.remove(); no(new Error('The payment window could not open. Check your internet, or pay at the counter.')) }
    document.head.appendChild(s)
  })
  return loading
}

export async function openRazorpay({ checkout, info, onPaid, onClose }) {
  await load()
  new window.Razorpay({
    key: checkout.key_id, order_id: checkout.gateway_order, amount: checkout.amount, currency: 'INR',
    name: info.outlet, description: `Table ${info.table}`, theme: { color: info.accent },
    handler: onPaid, modal: { ondismiss: onClose },
  }).open()
}
