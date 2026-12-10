import Overview from './Overview'
import Product from './Product'
import Device from './Device'
import Bind from './Bind'

export default function Iot({ sub }) {
  if (sub === 'product') return <Product />
  if (sub === 'device') return <Device />
  if (sub === 'bind') return <Bind />
  return <Overview />
}
