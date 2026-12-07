import { Mail, Reply } from 'lucide-react'
import { NavLink } from 'react-router-dom'

export function MessageNavigation() {
  return (
    <nav className="message-navigation" aria-label="消息分类">
      <NavLink to="/messages/replies"><Reply size={16} aria-hidden="true" />回复我的</NavLink>
      <NavLink to="/messages" end><Mail size={16} aria-hidden="true" />管理员留言</NavLink>
    </nav>
  )
}
