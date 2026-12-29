# O cofre

O cofre é para aqueles poucos arquivos que ninguém mais deve ler, nem mesmo quem administra o servidor. Eles são criptografados no seu
navegador, no seu celular ou no seu computador antes de serem enviados. O servidor não vê nem os nomes nem o conteúdo deles.

<Shot name="vault" alt="O cofre aberto" />

## Criar um cofre {#make-one}

1. Abra **Cofre**. No navegador, isso exige o endereço `https://` do seu servidor.
2. Escolha uma senha com pelo menos 10 caracteres. Use uma diferente da senha da sua conta.
3. **Guarde a chave de recuperação.** Ela é mostrada uma única vez e é o único jeito de entrar se você esquecer a senha. Guarde-a fora deste servidor.

Se você perder tanto a senha quanto a chave de recuperação, os arquivos estarão perdidos para sempre. Ninguém poderá abri-los para você.

## Usar o cofre {#use-it}

- O cofre abre com a senha dele, ou com uma chave de acesso ou sua digital, depois que você ativar essa opção.
- Fotos e filmes abrem no mesmo visualizador de sempre. No aplicativo, um filme também reproduz em uma janela pequena ou em segundo plano, e o celular então diz só que algo do cofre está reproduzindo, não o quê.
- **O que você exclui ali some de vez.** Não vai para a lixeira, onde ninguém conseguiria abrir.
- Mover um arquivo para dentro criptografa o arquivo e depois exclui o original e suas versões. Cópias anteriores, como as de um backup, continuam como estavam: o arquivo fica protegido daqui para frente, não antes.
- No navegador, você pode arrastar uma pasta inteira e soltá-la no cofre aberto ou escolher uma pasta com **Enviar pasta**. O envio parou no meio? Adicione a mesma pasta
  de novo. O que já está no cofre não será enviado outra vez.
- Um celular pode [fazer backup de pastas](/use/phone-backup) para dentro do cofre mesmo enquanto ele estiver trancado. Assim ele pode adicionar arquivos, mas não
  lê-los. Um computador pode fazer o mesmo com [o programa para computador](/use/computer#into-the-vault). Se você perder o celular ou o computador, remova o aparelho da
  lista em **Dispositivos**. Se o aparelho não estiver na lista ou se o cofre que ele conhece for diferente do que está no seu servidor, ele não enviará nada até você digitar
  a senha do cofre nesse aparelho.
- No aplicativo, você pode escolher que o cofre abra **somente no aplicativo**. Um servidor invadido poderia alterar a página web que pede sua senha; o aplicativo não vem do servidor.

## O que o servidor ainda vê {#what-the-server-still-sees}

Quantos arquivos existem, qual é o tamanho deles e quando foram alterados.

## Como ele é protegido {#how-it-is-protected}

Cada arquivo tem sua própria chave e é criptografado com AES-256-GCM. A chave de todos eles só abre com a senha do seu cofre (Argon2id) ou com sua chave de recuperação, e ambas ficam com você. [O projeto completo](https://github.com/keptbox/keptbox/blob/main/docs/adr/0017-vault.md) e [nossa própria revisão dele](https://github.com/keptbox/keptbox/blob/main/docs/reviews/2026-11-vault-review.md) são públicos, então qualquer pessoa pode verificá-los.

Como tudo o que você não poderia substituir, mantenha uma segunda cópia do que está no cofre.
