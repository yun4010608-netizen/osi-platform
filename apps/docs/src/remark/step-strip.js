// 첫 h2 앞에 진행 띠 자리를 둔다. 띠는 front matter 에 `steps: true` 가 있는 문서에서만 그려진다 (StepStrip).
export default function stepStrip() {
  return (tree) => {
    const at = tree.children.findIndex((node) => node.type === 'heading' && node.depth === 2)
    if (at < 0) return
    tree.children.splice(at, 0, { type: 'mdxJsxFlowElement', name: 'StepStrip', attributes: [], children: [] })
  }
}
