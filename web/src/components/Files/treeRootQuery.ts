/** The `&root=` tail of a /api/files/tree request: the folder the tree is
 *  browsing (the FileTree's activeRoot). The server answers with node paths
 *  relative to it, so nested paths stay consistent with the root the user
 *  re-rooted to. Appended last so the earlier query parameters keep their exact
 *  order. Shared by FileTree and FilePicker. */
export function treeRootQuery(root: string | undefined): string {
  return root ? `&root=${encodeURIComponent(root)}` : "";
}
