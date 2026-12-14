# Em um Raspberry Pi

Um Raspberry Pi 4 ou mais novo é um ótimo lar para o KeptBox: pequeno, silencioso e barato para deixar ligado. Use um sistema de **64 bits**:
`uname -m` deve responder `aarch64`.

::: tip Novidade
A versão para Pi já rodou em emulador, mas ainda em poucos aparelhos reais. Se algo não funcionar no seu,
[conte para a gente](https://github.com/keptbox/keptbox/issues).
:::

1. **Conecte um disco** e use-o para seus arquivos. Cartão de memória é pequeno e se desgasta; um disco USB ou SSD é melhor.
   [Qual disco usar](/start/disk) explica qual sistema de arquivos escolher e como montá-lo na inicialização.
2. **Instale o KeptBox** [com Docker](/start/docker), que é o jeito mais simples no Pi, ou
   [sem Docker](/start/linux), usando o arquivo que termina em `linux-arm64`.
3. Sem Docker, o reconhecimento de rostos em fotos e as miniaturas de vídeos e PDFs precisam de alguns pacotes do sistema:

   ```sh
   sudo apt install ffmpeg poppler-utils python3-opencv
   ```

   Depois, reinicie o KeptBox.

Na primeira vez em que lê uma biblioteca grande de fotos, o Pi fica ocupado por um tempo. Você pode continuar usando enquanto isso.
