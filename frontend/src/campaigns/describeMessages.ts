/** Says how many messages there are, such as "1,200 SMS and 1 email". */
export function describeMessages(sms: number, emails: number) {
  const parts = []
  if (sms > 0) parts.push(`${sms.toLocaleString('en-US')} SMS`)
  if (emails > 0) parts.push(emails === 1 ? '1 email' : `${emails.toLocaleString('en-US')} emails`)
  return parts.join(' and ')
}
