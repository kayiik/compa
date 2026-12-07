# Native-language review queue

The non-English locales below contain machine-written/draft translations and
have no recorded native-language review for the current UI. Passing key and
placeholder checks is not a language-quality review. Contributions are welcome.

| Locale               | File                             | Review scope                                                            | Native review recorded |
| -------------------- | -------------------------------- | ----------------------------------------------------------------------- | ---------------------- |
| Brazilian Portuguese | [pt-br.json](locales/pt-br.json) | All keys; prioritize call controls, permissions, approvals and recovery | No                     |
| Chinese              | [zh.json](locales/zh.json)       | All keys; prioritize call controls, permissions, approvals and recovery | No                     |
| Czech                | [cs.json](locales/cs.json)       | All keys; prioritize call controls, permissions, approvals and recovery | No                     |
| Bengali (India)      | [bn-in.json](locales/bn-in.json) | All keys; prioritize call controls, permissions, approvals and recovery | No                     |

The current voice work added/changed `call.*`, `chat.voice.*` and `voice.*`.
The optional local hardware guidance work also added
`pages.agent.skills.bundled_*`. Earlier model, configuration, chat and channel
strings also remain in this queue. Review the visible result, not only a JSON
diff: Space/Escape controls, muted fallback, Stop confirmation, actual task
status and error recovery must keep their meaning. Product/model/provider names
stay literal.

Use [en.json](locales/en.json) for keys and interpolation. Preserve placeholders
and plural rules. Run the i18n tests and formatting checks, and record a reviewer,
date and namespace scope here when a native review actually happens. English
copy improvements are welcome too; this file makes no blanket approval claim.
