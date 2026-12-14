export const limits = {
  workflowName: 100,
  organizationName: 100,
  apiKeyName: 100,
  actions: 10,
  url: 2048,
  email: 254,
  subject: 200,
}

const eventNamePattern = /^[a-z0-9][a-z0-9._-]{0,99}$/
const emailPattern = /^[^\s@<>,;"]+@[^\s@<>,;"]+\.[^\s@<>,;"]+$/

export function validateEventName(value: string): string | undefined {
  if (!value) {
    return 'Event name is required'
  }
  if (!eventNamePattern.test(value)) {
    return 'Use lowercase letters, digits, dots, dashes or underscores (up to 100), starting with a letter or digit'
  }
  return undefined
}

export function validateUrl(value: string): string | undefined {
  if (!value) {
    return 'URL is required'
  }
  if (value.length > limits.url) {
    return `URL must be at most ${limits.url} characters`
  }
  try {
    const url = new URL(value)
    if (url.protocol !== 'http:' && url.protocol !== 'https:') {
      return 'URL must start with http:// or https://'
    }
  } catch {
    return 'Enter a valid URL'
  }
  return undefined
}

export function validateEmail(value: string): string | undefined {
  if (!value) {
    return 'Email is required'
  }
  if (value.length > limits.email || !emailPattern.test(value)) {
    return 'Enter a single valid email address'
  }
  return undefined
}

export function validateSubject(value: string): string | undefined {
  if (!value.trim()) {
    return 'Subject is required'
  }
  if ([...value].length > limits.subject) {
    return `Subject must be at most ${limits.subject} characters`
  }
  return undefined
}
