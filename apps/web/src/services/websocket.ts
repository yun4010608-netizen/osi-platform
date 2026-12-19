/** WebSocket 연결 관리 클래스 */
export class WebSocketService {
  private ws: WebSocket | null = null

  /** WebSocket 연결을 시작한다 */
  connect(url: string): void {
    this.ws = new WebSocket(url)
  }

  /** WebSocket 연결을 종료한다 */
  disconnect(): void {
    this.ws?.close()
    this.ws = null
  }
}

export default new WebSocketService()
