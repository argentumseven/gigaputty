// xterm may finish many writes during one turn. Return credit only for
// completed bytes, once per batch and independently for each terminal.
export class CompletedWrites {
  private bytes = 0;
  constructor(private readonly ack: (count: number) => void) {}

  write(term: { write(data: Uint8Array, done: () => void): void }, data: Uint8Array, n: number) {
    term.write(data, () => {
      this.bytes += n;
      if (this.bytes !== n) return;
      queueMicrotask(() => {
        const total = this.bytes;
        this.bytes = 0;
        this.ack(total);
      });
    });
  }
}
