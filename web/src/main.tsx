import 'font-awesome/css/font-awesome.min.css'
import './index.css'
import { createRoot } from 'react-dom/client'

createRoot(document.getElementById('root')!).render(
  <main className="grid min-h-screen place-items-center text-xl">
    <p>
      <i className="fa fa-newspaper-o mr-2" aria-hidden="true" />
      NewsDesk
    </p>
  </main>,
)
