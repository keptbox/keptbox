---
description: KeptBox'ı CasaOS, ZimaOS, Portainer, Dockge ve diğer ev sunucusu sistemlerine tek bir compose dosyasıyla kurun.
---

# Ev sunucusu sistemine kurulum

CasaOS, ZimaOS ve benzeri sistemler sunucunuzdaki uygulamaları tek bir sayfada toplar. Docker uygulamalarını çalıştırırlar, yani KeptBox'ı da.

## CasaOS ve ZimaOS {#casaos-and-zimaos}

1. **Uygulama Mağazası**'nı açın, **Özel Kurulum**'a girin ve içe aktarma düğmesini seçin.
2. Bu dosyayı **Docker Compose** alanına yapıştırıp onaylayın:

<<< ../../../deploy/casaos/docker-compose.yml

3. Kurulumu yapın ve KeptBox'ı başlangıç sayfasından açın.

Dosyalarınız `/DATA/AppData/keptbox/data/files/<username>/` altında. Dosyaları başka bir diskte tutmak istiyorsanız kurulumdan önce volume tanımında `:` işaretinden önceki yolu değiştirin; örneğin `/DATA/AppData/keptbox/data` yerine `/mnt/hdd/keptbox` yazın.

::: tip Mağazada var mı?
KeptBox henüz onların uygulama mağazalarında yok. İlk sürümden sonra başvuracağız.
:::

## Portainer, Dockge ve diğerleri {#portainer-dockge-and-others}

Docker Compose dosyasını kabul eden her sistemde KeptBox'ı çalıştırabilirsiniz. Yeni bir stack oluşturun ve şunu yapıştırın:

<<< ../../../deploy/compose.yml

Bu durumda `./data` klasörü stack dosyasının yanında yer alır. Dosyalarınız başka bir yerde olsun istiyorsanız bunun yerine tam bir yol yazın.

Sonraki: [İlk adımlar](/start/first-steps).
