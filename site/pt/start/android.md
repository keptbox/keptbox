# O aplicativo Android

<Shot phone name="phone-home" alt="A página Início do aplicativo: espaço livre e as fotos e arquivos mais recentes" />

## Instalar {#install-it}

O aplicativo precisa do Android 7.0 ou mais recente.

<p class="buttons">
<a class="kb-button big brand" href="https://github.com/keptbox/keptbox/releases/latest/download/KeptBox.apk">Baixar para Android</a>
</p>

Abra o arquivo no celular. O Android pede uma vez para permitir a instalação pelo navegador: permita. No computador, [escaneie o código](/download) com o celular.

O [Obtainium](https://github.com/ImranR98/Obtainium) também pode instalá-lo e mantê-lo atualizado. O próprio aplicativo
avisa quando sair uma versão nova.

## Entrar {#sign-in}

Digite o endereço do servidor, seu nome de usuário e sua senha. O endereço é o mesmo que você abre no navegador, com
`https://` se você usar. Se o endereço não for criptografado, o aplicativo avisa: tudo bem em casa, mas não fora dela.

## Em casa e fora {#at-home-and-away}

Em casa, o celular alcança o servidor diretamente, o que é bem mais rápido. No topo de *Configurações*, você pode informar os dois
endereços: o de casa, como `http://192.168.1.20:8080`, e o de fora. Com *Automática*, o aplicativo
usa o endereço de casa sempre que puder. Antes disso, o servidor precisa provar que é o seu, para o aplicativo não
entrar na máquina de um desconhecido em outra rede.

Se você só consegue acessar o servidor pelo [Tailscale](https://tailscale.com), marque **Ativar o Tailscale quando necessário** nessa mesma página. Se você abrir
o KeptBox e o servidor não responder, o aplicativo pede ao Tailscale que se conecte e continua sozinho assim que a conexão é feita. O KeptBox nunca
desativa o Tailscale. Para isso funcionar, você precisa ter o aplicativo do Tailscale no celular.

## Mais no aplicativo {#more-in-the-app}

- **Neste telefone** (*Configurações*): arquivos guardados no celular, para abrir sem conexão.
- **Bloquear o app** (*Configurações → Segurança*): pede sua digital ou o bloqueio de tela ao abrir.
- **Página inicial** (*Configurações → Aparência*): escolha o que aparece ao abrir o aplicativo. Pode ser Início, Meus arquivos, todas as fotos e vídeos, só fotos, só vídeos, álbuns
  ou músicas. Um pontinho em Início na barra indica que há algo esperando por você lá.
- **Estilo** e **Início** (*Configurações → Aparência*): como o aplicativo fica, quais ícones você pode escolher para seus arquivos (letras ou símbolos) e o que a página Início mostra.
- **Registros** (*Configurações*): o que o aplicativo fez, caso um backup ou envio não saia como deveria.
