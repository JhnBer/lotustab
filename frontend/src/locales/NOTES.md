# Translator notes

Context for strings whose English text is ambiguous. `en.json` is the source catalog; these notes are not loaded by the app.

| Key | Note |
| --- | --- |
| `common.refresh` | Reloads data from the database, discarding unsaved changes. Not an SQL UPDATE. |
| `common.schema` | Table structure (DDL) without data. |
| `common.selected` | {n} counts items (tables or result sets). |
| `common.truncated` | The result was cut off, so not all rows are shown. |
| `about.downloaded` | {version} is empty or a version number with a leading space. Same for downloading and ready. |
| `query.closeAll` | "Tabs" are editor tabs, not tags or labels. |
| `results.refreshTable` | Reloads the table from the database. Not an SQL UPDATE. |
| `results.setValueFor` | {count} is a number with a noun, for example "3 cells". |
| `results.copyRows` | {count} is a number with a noun, for example "3 rows". Same for cloneRows, deleteRows and restoreRows. |
| `results.colNull` | Column header over a checkbox: whether the column is nullable. |
| `results.colExtra` | Column header in the table structure view for extra column attributes. |
| `results.refreshStructure` | Reloads the table structure from the database. Does not modify it. |
| `results.raw` | View mode showing the unformatted value, opposite of Tree. invalidJson refers to it by name. |
| `export.drop` | Schema export mode: drop the table, then create it again. |
| `search.all` | Tab in quick search: results of every kind. |
| `search.run` | Hint next to the Enter key: runs the selected action. Not running SQL. |
| `localePrompt.message` | Toast on launch when the OS language is one LotusTab ships but the UI uses another. {language} is that language's own name, for example Español or 日本語. The toast shows this line twice: in the current UI language and in the suggested one. Settings is the Settings page. |
| `localePrompt.try` | Button in that toast. Always shown in the suggested language; it switches the UI to {language} at once (the user can switch back in Settings). |
